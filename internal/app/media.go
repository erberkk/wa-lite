package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"wa-lite/internal/imaging"
	"wa-lite/internal/platform/win32"
	"wa-lite/internal/store"
)

var (
	dlMu      sync.Mutex
	dlPending = map[string]*dlCall{} // one download per message, however many callers
	dlSem     = make(chan struct{}, 3)
)

type dlCall struct {
	done chan struct{}
	path string
	err  error
}

var extByMime = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
	"video/mp4": ".mp4", "video/quicktime": ".mov", "video/3gpp": ".3gp",
	"audio/ogg": ".ogg", "audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/aac": ".aac", "audio/amr": ".amr",
	"application/pdf": ".pdf",
}

func extFor(m store.Msg) string {
	if e := filepath.Ext(m.FileName); e != "" {
		return e
	}
	mt := strings.TrimSpace(strings.SplitN(m.Mime, ";", 2)[0])
	if e, ok := extByMime[mt]; ok {
		return e
	}
	return ".bin"
}

// SafeName makes s usable as a Windows file name.
func SafeName(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|@`, r) {
			return '_'
		}
		return r
	}, s)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// EnsureLocal returns a path to the message's media on disk, downloading it once if needed.
func (a *App) EnsureLocal(m store.Msg) (string, error) {
	if m.Local != "" && fileExists(m.Local) {
		return m.Local, nil
	}
	path := filepath.Join(subDir("media"), SafeName(m.ID)+extFor(m))
	if m.Kind == store.KindSticker {
		// The same sticker is sent again and again: keep one file per sticker content.
		if p := stickerPath(a.db.Raw(m.Chat, m.ID)); p != "" {
			path = p
		}
	}
	if fileExists(path) {
		if m.Local != path {
			a.db.SetLocal(m.Chat, m.ID, path)
		}
		return path, nil
	}

	key := m.Key()
	dlMu.Lock()
	if c, ok := dlPending[key]; ok {
		dlMu.Unlock()
		<-c.done
		return c.path, c.err
	}
	c := &dlCall{done: make(chan struct{})}
	dlPending[key] = c
	dlMu.Unlock()
	a.set(func() { a.busy[key] = true })

	c.path, c.err = a.download(m, path)

	a.set(func() { delete(a.busy, key) })
	dlMu.Lock()
	delete(dlPending, key)
	dlMu.Unlock()
	close(c.done)
	return c.path, c.err
}

func (a *App) download(m store.Msg, path string) (string, error) {
	dlSem <- struct{}{}
	defer func() { <-dlSem }()
	cli := a.client()
	if cli == nil {
		return "", errors.New("bağlı değil")
	}
	raw := a.db.Raw(m.Chat, m.ID)
	if raw == nil {
		return "", errors.New("medya bilgisi yok")
	}
	var msg waE2E.Message
	if err := proto.Unmarshal(raw, &msg); err != nil {
		return "", err
	}
	var d whatsmeow.DownloadableMessage
	switch {
	case msg.GetImageMessage() != nil:
		d = msg.GetImageMessage()
	case msg.GetVideoMessage() != nil:
		d = msg.GetVideoMessage()
	case msg.GetAudioMessage() != nil:
		d = msg.GetAudioMessage()
	case msg.GetDocumentMessage() != nil:
		d = msg.GetDocumentMessage()
	case msg.GetStickerMessage() != nil:
		d = msg.GetStickerMessage()
	default:
		return "", errors.New("desteklenmeyen medya")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	data, err := cli.Download(ctx, d)
	if err != nil {
		log.Printf("download %s: %v", m.ID, err)
		return "", err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	a.db.SetLocal(m.Chat, m.ID, path)
	return path, nil
}

// stickerPath names a received sticker's cache file by the hash of its content.
// Received stickers are only cached here; they join the sticker tray when the
// user saves them (see SaveSticker) or has them as favourites on the phone.
func stickerPath(raw []byte) string {
	var msg waE2E.Message
	if raw == nil || proto.Unmarshal(raw, &msg) != nil {
		return ""
	}
	sum := msg.GetStickerMessage().GetFileSHA256()
	if len(sum) == 0 {
		return ""
	}
	return filepath.Join(subDir(filepath.Join("media", "stickercache")), hex.EncodeToString(sum)+".webp")
}

// OpenMedia downloads if needed and opens the file with its default Windows app.
func (a *App) OpenMedia(m store.Msg) {
	p, err := a.EnsureLocal(m)
	if err != nil {
		a.ShowToast("İndirilemedi: " + err.Error())
		return
	}
	win32.ShellOpen(p)
}

// SaveMedia copies the media into the user's Downloads folder.
func (a *App) SaveMedia(m store.Msg) {
	p, err := a.EnsureLocal(m)
	if err != nil {
		a.ShowToast("İndirilemedi: " + err.Error())
		return
	}
	name := m.FileName
	if name == "" {
		name = "WA " + time.Unix(m.TS, 0).Format("2006-01-02 15.04.05") + extFor(m)
	}
	dst := UniquePath(filepath.Join(win32.DownloadsDir(), SafeName(name)))
	if err := copyFile(p, dst); err != nil {
		a.ShowToast("Kaydedilemedi: " + err.Error())
		return
	}
	a.ShowToast("Kaydedildi · " + filepath.Base(dst))
}

// CopyImage puts a photo or sticker on the Windows clipboard.
func (a *App) CopyImage(m store.Msg) {
	p, err := a.EnsureLocal(m)
	if err != nil {
		a.ShowToast("Kopyalanamadı: " + err.Error())
		return
	}
	img, err := imaging.DecodeFile(p)
	if err != nil {
		a.ShowToast("Kopyalanamadı")
		return
	}
	if win32.WriteClipboardImage(a.Window(), img) {
		a.ShowToast("Resim kopyalandı")
	} else {
		a.ShowToast("Kopyalanamadı")
	}
}

// SavePasted stores clipboard image bytes as a file and queues it for sending.
func (a *App) SavePasted(png []byte) {
	p := UniquePath(filepath.Join(subDir("media"), "Yapıştırılan görsel "+time.Now().Format("15.04.05")+".png"))
	if err := os.WriteFile(p, png, 0o600); err != nil {
		a.ShowToast("Görsel yapıştırılamadı: " + err.Error())
		return
	}
	a.AddAttachments([]string{p})
}

// UniquePath returns p, or "p (2)", "p (3)", ... if it already exists.
func UniquePath(p string) string {
	if !fileExists(p) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !fileExists(q) {
			return q
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
