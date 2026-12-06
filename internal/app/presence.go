package app

import (
	"context"
	"log"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// presenceOf returns the chat's presence record, creating it. Call with a.mu held.
func (a *App) presenceOf(chat string) *presence {
	p := a.presence[chat]
	if p == nil {
		p = &presence{typers: map[string]typer{}}
		a.presence[chat] = p
	}
	return p
}

func (a *App) handlePresence(v *events.Presence) {
	jid := a.norm(a.client(), v.From).String()
	a.set(func() {
		p := a.presenceOf(jid)
		p.online = !v.Unavailable
		if !v.LastSeen.IsZero() {
			p.lastSeen = v.LastSeen
		}
	})
}

func (a *App) handleChatPresence(v *events.ChatPresence) {
	cli := a.client()
	chat := a.norm(cli, v.Chat).String()
	sender := a.norm(cli, v.Sender).String()
	name := a.resolveName(sender)
	a.set(func() {
		p := a.presenceOf(chat)
		if v.State == types.ChatPresenceComposing {
			p.typers[sender] = typer{name: name, at: time.Now()}
		} else {
			delete(p.typers, sender)
		}
	})
	time.AfterFunc(21*time.Second, a.changed) // let a stale "typing…" expire on screen
}

func (a *App) stopTyping(chat, sender string) {
	a.mu.Lock()
	if p := a.presence[chat]; p != nil {
		delete(p.typers, sender)
	}
	a.mu.Unlock()
}

// updateAvailability mirrors WhatsApp Web: "online" while the window has focus.
// Contacts' presence is only delivered to us while we are available.
func (a *App) updateAvailability() {
	cli := a.client()
	if cli == nil || !cli.IsConnected() || cli.Store.PushName == "" {
		return
	}
	state := types.PresenceUnavailable
	if a.Focused() {
		state = types.PresenceAvailable
	}
	if err := cli.SendPresence(context.Background(), state); err != nil {
		log.Printf("presence: %v", err)
		return
	}
	a.mu.Lock()
	sel := a.selected
	a.mu.Unlock()
	if state == types.PresenceAvailable && sel != "" {
		a.subscribePresence(sel)
	}
}

func (a *App) subscribePresence(chat string) {
	cli := a.client()
	if cli == nil || !cli.IsConnected() || strings.HasSuffix(chat, "@"+types.GroupServer) {
		return
	}
	if j, err := types.ParseJID(chat); err == nil {
		if err := cli.SubscribePresence(context.Background(), j); err != nil {
			log.Printf("subscribe presence: %v", err)
		}
	}
}
