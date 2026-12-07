package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"wa-lite/internal/imaging"
	"wa-lite/internal/store"
)

func stickerDir() string { return subDir(filepath.Join("media", "stickers")) }

// Stickers lists the stickers known to this device (received, sent or added),
// most recently used first.
func Stickers() []string {
	ents, err := os.ReadDir(stickerDir())
	if err != nil {
		return nil
	}
	type f struct {
		p string
		t time.Time
	}
	var fs []f
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".webp") {
			continue
		}
		if i, err := e.Info(); err == nil && i.Size() > 0 {
			fs = append(fs, f{filepath.Join(stickerDir(), e.Name()), i.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.After(fs[j].t) })
	out := make([]string, len(fs))
	for i, x := range fs {
		out[i] = x.p
	}
	return out
}

// AddStickers copies .webp files into the sticker collection.
func (a *App) AddStickers(paths []string) int {
	n := 0
	for _, p := range paths {
		if strings.ToLower(filepath.Ext(p)) != ".webp" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		sum := sha256.Sum256(b)
		dst := filepath.Join(stickerDir(), hex.EncodeToString(sum[:])+".webp")
		if os.WriteFile(dst, b, 0o600) == nil {
			n++
		}
	}
	if n == 0 {
		a.ShowToast("Yalnızca .webp dosyaları çıkartma olarak eklenebilir")
	} else {
		a.ShowToast(fmt.Sprintf("%d çıkartma eklendi", n))
	}
	return n
}

// SendSticker sends a sticker file to chat.
func (a *App) SendSticker(chat, path string, reply *Reply) {
	cli := a.client()
	if !a.connected() {
		a.set(func() { a.err = "Bağlantı yok, çıkartma gönderilemedi." })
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
	now := time.Now()
	os.Chtimes(path, now, now) // recently used floats to the top
	w, h := 512, 512
	if img, err := imaging.DecodeWebP(data); err == nil {
		w, h = img.Bounds().Dx(), img.Bounds().Dy()
	}
	id := cli.GenerateMessageID()
	own := ownJID(cli)
	m := store.Msg{ID: id, Chat: chat, ChatRaw: chat, Sender: own, SenderRaw: own, FromMe: true, TS: a.db.OrderTS(chat, now.Unix()),
		Read: true, State: store.StateSending, Kind: store.KindSticker, Mime: "image/webp",
		Local: path, Size: int64(len(data)), W: w, H: h}
	store.Insert(a.db, m)
	a.db.MarkReadLocal(chat)
	a.refresh(chat)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	up, err := cli.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		a.finishSend(chat, id, fmt.Errorf("yükleme: %w", err))
		return
	}
	st := &waE2E.StickerMessage{Mimetype: proto.String("image/webp"),
		URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
		FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
		Width: proto.Uint32(uint32(w)), Height: proto.Uint32(uint32(h)),
		IsAnimated: proto.Bool(bytes.Contains(data[:min(len(data), 4096)], []byte("ANIM")))}
	if reply != nil {
		st.ContextInfo = &waE2E.ContextInfo{StanzaID: &reply.ID, Participant: &reply.SenderRaw}
	}
	msg := &waE2E.Message{StickerMessage: st}
	a.db.SetRaw(chat, id, rawMedia(msg))
	_, err = cli.SendMessage(context.Background(), to, msg, whatsmeow.SendRequestExtra{ID: id})
	a.finishSend(chat, id, err)
}

// SaveSticker adds a received sticker to the tray, like "add to favourites".
func (a *App) SaveSticker(m store.Msg) {
	p, err := a.EnsureLocal(m)
	if err != nil {
		a.ShowToast("İndirilemedi: " + err.Error())
		return
	}
	if a.AddStickers([]string{p}) > 0 {
		a.changed()
	}
}

// stickerSlots bounds parallel favourite-sticker downloads.
var stickerSlots = make(chan struct{}, 4)

// syncFavoriteSticker mirrors the phone's starred stickers into the tray (and
// removes the ones un-starred there). Only favourites are saved automatically.
func (a *App) syncFavoriteSticker(act *waSyncAction.StickerAction) {
	cli := a.client()
	if act == nil || cli == nil || act.GetDirectPath() == "" {
		return
	}
	dst := filepath.Join(stickerDir(), "fav-"+hex.EncodeToString(act.GetFileEncSHA256())+".webp")
	if !act.GetIsFavorite() {
		os.Remove(dst)
		a.changed()
		return
	}
	if fileExists(dst) {
		return
	}
	stickerSlots <- struct{}{} // a full sync delivers every favourite at once
	defer func() { <-stickerSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	data, err := cli.DownloadMediaWithPath(ctx, act.GetDirectPath(), act.GetFileEncSHA256(), nil, act.GetMediaKey(), whatsmeow.MediaImage, "image", true)
	if err != nil || len(data) == 0 {
		log.Printf("favourite sticker %x: %v", act.GetFileEncSHA256()[:min(6, len(act.GetFileEncSHA256()))], err)
		return
	}
	if os.WriteFile(dst, data, 0o600) == nil {
		a.changed()
	}
}
