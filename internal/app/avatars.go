package app

import (
	"context"
	"errors"
	"image"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"wa-lite/internal/imaging"
)

var (
	avatarSem   = make(chan struct{}, 2) // stay gentle with the server
	avatarGenMu sync.Mutex
	avatarGen   = map[string]int{} // bumped when a picture changes so the UI drops its copy
)

func avatarChanged(jid string) {
	avatarGenMu.Lock()
	avatarGen[jid]++
	avatarGenMu.Unlock()
}

// AvatarVersion changes whenever jid's picture changes; the UI keys its cache on it.
func AvatarVersion(jid string) int {
	avatarGenMu.Lock()
	defer avatarGenMu.Unlock()
	return avatarGen[jid]
}

// ErrNoAvatar means the contact has no (visible) picture.
var ErrNoAvatar = errors.New("no avatar")

// Avatar returns the contact's or group's picture scaled to px, using a 3-day disk cache.
func (a *App) Avatar(jid string, px int) (image.Image, error) {
	path := filepath.Join(subDir("avatars"), SafeName(jid)+".jpg")
	picID, fetched := a.db.AvatarInfo(jid)
	have := fileExists(path)
	load := func() (image.Image, error) {
		img, err := imaging.DecodeFile(path)
		if err != nil {
			return nil, err
		}
		return imaging.Cover(img, image.Pt(px, px)), nil
	}
	if time.Since(time.Unix(fetched, 0)) < 72*time.Hour {
		if picID == "" || !have {
			return nil, ErrNoAvatar
		}
		return load()
	}
	cli := a.client()
	if cli == nil || !cli.IsConnected() {
		if have {
			return load()
		}
		return nil, ErrNoAvatar
	}
	j, err := types.ParseJID(jid)
	if err != nil {
		return nil, err
	}

	avatarSem <- struct{}{}
	defer func() { time.Sleep(200 * time.Millisecond); <-avatarSem }()
	params := &whatsmeow.GetProfilePictureParams{Preview: true}
	if have {
		params.ExistingID = picID
	}
	info, err := cli.GetProfilePictureInfo(context.Background(), j, params)
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		os.Remove(path)
		a.db.SetAvatar(jid, "", time.Now().Unix())
		return nil, ErrNoAvatar
	case err != nil:
		log.Printf("avatar %s: %v", jid, err)
		if have {
			return load()
		}
		return nil, ErrNoAvatar
	case info == nil: // unchanged
		a.db.SetAvatar(jid, picID, time.Now().Unix())
		return load()
	}
	resp, err := http.Get(info.URL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, ErrNoAvatar
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	a.db.SetAvatar(jid, info.ID, time.Now().Unix())
	return load()
}
