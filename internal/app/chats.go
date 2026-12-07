package app

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

// ShowArchive switches the sidebar between the normal list and the archive.
func (a *App) ShowArchive(v bool) {
	a.set(func() { a.archView, a.chatLimit = v, chatPage })
	a.reloadChats()
}

// PinChat pins or unpins a chat here and on the phone.
func (a *App) PinChat(chat string, pin bool) {
	a.db.SetPinned(chat, pin)
	a.reloadChats()
	a.syncState(chat, func(j types.JID) appstate.PatchInfo { return appstate.BuildPin(j, pin) })
}

// MovePinned moves a pinned chat up (negative) or down (positive) by n places.
func (a *App) MovePinned(chat string, n int) {
	list := a.db.PinnedJIDs()
	from := -1
	for i, j := range list {
		if j == chat {
			from = i
		}
	}
	if from < 0 || n == 0 {
		return
	}
	to := min(max(from+n, 0), len(list)-1)
	list = append(list[:from], list[from+1:]...)
	list = append(list[:to], append([]string{chat}, list[to:]...)...)
	a.db.SetPinOrder(list)
	a.reloadChats()
}

// ArchiveChat archives or restores a chat here and on the phone.
func (a *App) ArchiveChat(chat string, archive bool, lastTS int64) {
	a.db.SetArchived(chat, archive)
	a.reloadChats()
	a.syncState(chat, func(j types.JID) appstate.PatchInfo {
		return appstate.BuildArchive(j, archive, time.Unix(lastTS, 0), nil)
	})
}

func (a *App) syncState(chat string, build func(types.JID) appstate.PatchInfo) {
	cli := a.client()
	if cli == nil || !cli.IsConnected() {
		return
	}
	j, err := types.ParseJID(chat)
	if err != nil {
		return
	}
	if err := cli.SendAppState(context.Background(), build(j)); err != nil {
		log.Printf("app state: %v", err)
	}
}

// appStateMarker records that the full app state sync ran. Bump its version
// when a new kind of synced state is handled, so existing installs fetch it
// once (v2: favourite stickers).
const appStateMarker = "appstate-synced-v2"

// syncChatFlags pulls pinned/archived chats and favourite stickers from the
// phone once; later changes arrive as events.
func (a *App) syncChatFlags() {
	marker := filepath.Join(DataDir(), appStateMarker)
	if _, err := os.Stat(marker); err == nil {
		return
	}
	cli := a.client()
	if cli == nil {
		return
	}
	for _, name := range []appstate.WAPatchName{appstate.WAPatchRegularHigh, appstate.WAPatchRegular, appstate.WAPatchRegularLow} {
		if err := cli.FetchAppState(context.Background(), name, true, false); err != nil {
			log.Printf("fetch app state %s: %v", name, err)
			return
		}
	}
	os.WriteFile(marker, nil, 0o600)
	a.reloadChats()
}

// dropOpenChat closes the conversation when it was deleted elsewhere.
func (a *App) dropOpenChat(chat string) {
	a.set(func() {
		if a.selected == chat {
			a.selected, a.msgs = "", nil
		}
	})
}
