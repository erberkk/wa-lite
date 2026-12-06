package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"google.golang.org/protobuf/proto"
)

var (
	dlMu      sync.Mutex
	dlPending = map[string]*dlCall{}
	dlSem     = make(chan struct{}, 3)
)

type dlCall struct {
	done chan struct{}
	path string
	err  error
}

func mediaDir() string {
	d := filepath.Join(dataDir(), "media")
	os.MkdirAll(d, 0o700)
	return d
}

var extByMime = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
	"video/mp4": ".mp4", "video/quicktime": ".mov", "video/3gpp": ".3gp",
	"audio/ogg": ".ogg", "audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/aac": ".aac", "audio/amr": ".amr",
	"application/pdf": ".pdf",
}

func extFor(m Msg) string {
	if e := filepath.Ext(m.FileName); e != "" {
		return e
	}
	mt := strings.TrimSpace(strings.SplitN(m.Mime, ";", 2)[0])
	if e, ok := extByMime[mt]; ok {
		return e
	}
	return ".bin"
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r == '@' {
			return '_'
		}
		return r
	}, s)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ensureLocal returns a path to the message's media on disk, downloading it once if needed.
func (a *App) ensureLocal(m Msg) (string, error) {
	if m.Local != "" && fileExists(m.Local) {
		return m.Local, nil
	}
	path := filepath.Join(mediaDir(), safeName(m.ID)+extFor(m))
	if m.Kind == "sticker" {
		// The same sticker is sent again and again: keep one file per sticker content.
		if p := stickerPath(a.db.raw(m.Chat, m.ID)); p != "" {
			path = p
		}
	}
	if fileExists(path) {
		if m.Local != path {
			a.db.setLocal(m.Chat, m.ID, path)
		}
		return path, nil
	}
	key := m.Chat + "/" + m.ID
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

func (a *App) download(m Msg, path string) (string, error) {
	dlSem <- struct{}{}
	defer func() { <-dlSem }()
	cli := a.client()
	if cli == nil {
		return "", errors.New("bağlı değil")
	}
	raw := a.db.raw(m.Chat, m.ID)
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
		logf("download %s: %v", m.ID, err)
		return "", err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	a.db.setLocal(m.Chat, m.ID, path)
	return path, nil
}

// stickerPath names a sticker file by the hash of its content.
func stickerPath(raw []byte) string {
	var msg waE2E.Message
	if raw == nil || proto.Unmarshal(raw, &msg) != nil {
		return ""
	}
	sum := msg.GetStickerMessage().GetFileSHA256()
	if len(sum) == 0 {
		return ""
	}
	dir := filepath.Join(mediaDir(), "stickers")
	os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, hex.EncodeToString(sum)+".webp")
}

// openMedia downloads if needed and opens the file with its default Windows app.
func (a *App) openMedia(m Msg) {
	p, err := a.ensureLocal(m)
	if err != nil {
		a.showToast("İndirilemedi: " + err.Error())
		return
	}
	shellOpen(p)
}

// saveMedia copies the media into the user's Downloads folder.
func (a *App) saveMedia(m Msg) {
	p, err := a.ensureLocal(m)
	if err != nil {
		a.showToast("İndirilemedi: " + err.Error())
		return
	}
	name := m.FileName
	if name == "" {
		name = "WA " + time.Unix(m.TS, 0).Format("2006-01-02 15.04.05") + extFor(m)
	}
	dst := uniquePath(filepath.Join(downloadsDir(), safeName(name)))
	if err := copyFile(p, dst); err != nil {
		a.showToast("Kaydedilemedi: " + err.Error())
		return
	}
	a.showToast("İndirilenler'e kaydedildi: " + filepath.Base(dst))
}

func uniquePath(p string) string {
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

// ---------- decoding ----------

// fitScale returns the image scaled to fit within max (never upscaled).
func fitScale(src image.Image, max image.Point) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	s := min(float64(max.X)/float64(w), float64(max.Y)/float64(h), 1)
	nw, nh := int(float64(w)*s+0.5), int(float64(h)*s+0.5)
	if nw == w && nh == h {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, max1(nw), max1(nh)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// coverScale scales and center-crops to exactly size.
func coverScale(src image.Image, size image.Point) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	s := max(float64(size.X)/float64(w), float64(size.Y)/float64(h))
	cw, ch := int(float64(size.X)/s), int(float64(size.Y)/s)
	x0, y0 := b.Min.X+(w-cw)/2, b.Min.Y+(h-ch)/2
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rect(x0, y0, x0+cw, y0+ch), draw.Src, nil)
	return dst
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func decodeFile(path string) (image.Image, error) {
	if strings.EqualFold(filepath.Ext(path), ".webp") {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return decodeWebP(b)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// ---------- avatars ----------

var (
	avatarSem   = make(chan struct{}, 2)
	avatarGenMu sync.Mutex
	avatarGen   = map[string]int{} // bumped when a picture changes so the UI drops its cached copy
)

func avatarChanged(jid string) {
	avatarGenMu.Lock()
	avatarGen[jid]++
	avatarGenMu.Unlock()
}

func avatarVersion(jid string) int {
	avatarGenMu.Lock()
	defer avatarGenMu.Unlock()
	return avatarGen[jid]
}

var errNoAvatar = errors.New("no avatar")

// avatarImage returns the contact's or group's picture, scaled to px, using a 3-day disk cache.
func (a *App) avatarImage(jid string, px int) (image.Image, error) {
	dir := filepath.Join(dataDir(), "avatars")
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, safeName(jid)+".jpg")
	picID, fetched := a.db.avatarInfo(jid)
	have := fileExists(path)
	load := func() (image.Image, error) {
		img, err := decodeFile(path)
		if err != nil {
			return nil, err
		}
		return coverScale(img, image.Pt(px, px)), nil
	}
	if time.Since(time.Unix(fetched, 0)) < 72*time.Hour {
		if picID == "" || !have {
			return nil, errNoAvatar
		}
		return load()
	}
	cli := a.client()
	if cli == nil || !cli.IsConnected() {
		if have {
			return load()
		}
		return nil, errNoAvatar
	}
	j, err := types.ParseJID(jid)
	if err != nil {
		return nil, err
	}

	avatarSem <- struct{}{}
	defer func() { time.Sleep(200 * time.Millisecond); <-avatarSem }() // stay gentle with the server
	params := &whatsmeow.GetProfilePictureParams{Preview: true}
	if have {
		params.ExistingID = picID
	}
	info, err := cli.GetProfilePictureInfo(context.Background(), j, params)
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		os.Remove(path)
		a.db.setAvatar(jid, "", time.Now().Unix())
		return nil, errNoAvatar
	case err != nil:
		logf("avatar %s: %v", jid, err)
		if have {
			return load()
		}
		return nil, errNoAvatar
	case info == nil: // unchanged
		a.db.setAvatar(jid, picID, time.Now().Unix())
		return load()
	}
	resp, err := http.Get(info.URL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || resp.StatusCode != 200 {
		return nil, errNoAvatar
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	a.db.setAvatar(jid, info.ID, time.Now().Unix())
	return load()
}

// ---------- sending files ----------

var videoExts = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".3gp": "video/3gpp"}
var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".bmp": false}

func (a *App) addAttachments(paths []string) {
	a.set(func() { a.attach = append(a.attach, paths...) })
}

func (a *App) removeAttachment(i int) {
	a.set(func() {
		if i >= 0 && i < len(a.attach) {
			a.attach = append(a.attach[:i:i], a.attach[i+1:]...)
		}
	})
}

// sendComposed sends picked files (caption goes on the first) or a plain text.
func (a *App) sendComposed(chat, text string) {
	a.mu.Lock()
	files := a.attach
	a.attach = nil
	a.mu.Unlock()
	a.invalidate()
	if len(files) == 0 {
		if text != "" {
			a.send(chat, text)
		}
		return
	}
	for i, f := range files {
		caption := ""
		if i == 0 {
			caption = text
		}
		a.sendFile(chat, f, caption)
	}
}

func (a *App) sendFile(chat, path, caption string) {
	cli := a.client()
	if cli == nil || !cli.IsConnected() {
		a.set(func() { a.err = "Bağlantı yok, dosya gönderilemedi." })
		return
	}
	to, err := types.ParseJID(chat)
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		a.set(func() { a.err = "Dosya okunamadı: " + err.Error() })
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	id := cli.GenerateMessageID()
	own := a.ownJID(cli)
	m := Msg{ID: id, Chat: chat, ChatRaw: chat, Sender: own, SenderRaw: own, FromMe: true, TS: time.Now().Unix(),
		Text: caption, Read: true, State: stateSending, Local: path, Size: int64(len(data))}

	var img image.Image
	switch {
	case imageExts[ext]:
		img, _, err = image.Decode(bytes.NewReader(data))
		if err != nil {
			m.Kind = "doc"
			break
		}
		m.Kind, m.Mime = "image", "image/jpeg"
		if ext != ".jpg" && ext != ".jpeg" {
			var buf bytes.Buffer
			jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92})
			data = buf.Bytes()
			m.Size = int64(len(data))
		}
		m.W, m.H = img.Bounds().Dx(), img.Bounds().Dy()
	case videoExts[ext] != "":
		m.Kind, m.Mime = "video", videoExts[ext]
		if thumb := videoFrame(path); thumb != nil {
			img, _, _ = image.Decode(bytes.NewReader(thumb))
		}
		if img != nil {
			m.W, m.H = img.Bounds().Dx(), img.Bounds().Dy()
		}
	default:
		m.Kind = "doc"
	}
	if m.Kind == "doc" {
		m.FileName = filepath.Base(path)
		m.Mime = mimeFor(ext)
	}
	if img != nil {
		var buf bytes.Buffer
		jpeg.Encode(&buf, fitScale(img, image.Pt(96, 96)), &jpeg.Options{Quality: 70})
		m.Thumb = buf.Bytes()
	}

	insertMsg(a.db, m) // show it right away with a "sending" state
	a.db.markReadLocal(chat)
	a.refresh(chat)

	mt := map[string]whatsmeow.MediaType{"image": whatsmeow.MediaImage, "video": whatsmeow.MediaVideo, "doc": whatsmeow.MediaDocument}[m.Kind]
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	up, err := cli.Upload(ctx, data, mt)
	if err != nil {
		a.finishSend(chat, id, fmt.Errorf("yükleme: %w", err))
		return
	}
	msg := &waE2E.Message{}
	switch m.Kind {
	case "image":
		msg.ImageMessage = &waE2E.ImageMessage{Caption: strPtr(caption), Mimetype: proto.String(m.Mime),
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, JPEGThumbnail: m.Thumb,
			Width: proto.Uint32(uint32(m.W)), Height: proto.Uint32(uint32(m.H))}
	case "video":
		msg.VideoMessage = &waE2E.VideoMessage{Caption: strPtr(caption), Mimetype: proto.String(m.Mime),
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, JPEGThumbnail: m.Thumb}
		if m.W > 0 {
			msg.VideoMessage.Width, msg.VideoMessage.Height = proto.Uint32(uint32(m.W)), proto.Uint32(uint32(m.H))
		}
	default:
		msg.DocumentMessage = &waE2E.DocumentMessage{Caption: strPtr(caption), Mimetype: proto.String(m.Mime),
			FileName: proto.String(m.FileName), Title: proto.String(m.FileName),
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength}
	}
	a.db.Exec(`UPDATE messages SET raw=? WHERE chat=? AND id=?`, rawMedia(msg), chat, id)
	_, err = cli.SendMessage(context.Background(), to, msg, whatsmeow.SendRequestExtra{ID: id})
	a.finishSend(chat, id, err)
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func mimeFor(ext string) string {
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	case ".txt":
		return "text/plain"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "application/octet-stream"
}

// videoFrame grabs a JPEG frame with ffmpeg when it is installed; nil otherwise.
func videoFrame(path string) []byte {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil
	}
	cmd := exec.Command(ff, "-v", "quiet", "-ss", "0.5", "-i", path, "-frames:v", "1",
		"-vf", "scale=320:-2", "-f", "image2pipe", "-vcodec", "mjpeg", "-")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	return out
}
