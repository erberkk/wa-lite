package app

import (
	"context"
	"log"
	"regexp"
	"sort"
	"strings"

	"go.mau.fi/whatsmeow/types"

	"wa-lite/internal/store"
)

// resolveName picks the best display name: address book, group subject,
// push name, then the phone number.
func (a *App) resolveName(jidStr string) string {
	a.nameMu.Lock()
	if n, ok := a.nameCache[jidStr]; ok {
		a.nameMu.Unlock()
		return n
	}
	a.nameMu.Unlock()

	j, _ := types.ParseJID(jidStr)
	var ci types.ContactInfo
	if cli := a.client(); cli != nil && cli.Store.Contacts != nil && j.Server != types.GroupServer {
		ci, _ = cli.Store.Contacts.GetContact(context.Background(), j)
	}
	name := firstNonEmpty(ci.FullName, ci.FirstName)
	if name == "" && a.db != nil {
		name = a.db.Name(jidStr)
	}
	if name == "" {
		name = firstNonEmpty(ci.PushName, ci.BusinessName)
	}
	if name == "" {
		if j.Server == types.GroupServer {
			name = "Grup"
		} else {
			name = "+" + j.User
		}
	}
	a.nameMu.Lock()
	a.nameCache[jidStr] = name
	a.nameMu.Unlock()
	return name
}

func (a *App) clearNames() {
	a.nameMu.Lock()
	a.nameCache = map[string]string{}
	a.nameMu.Unlock()
}

var mentionRe = regexp.MustCompile(`@(\d{6,})`)

// nameMentions turns "@905551234567" / "@<lid>" into "@Name" when we know the person.
func (a *App) nameMentions(text string) string {
	cli := a.client()
	return mentionRe.ReplaceAllStringFunc(text, func(m string) string {
		user := m[1:]
		for _, server := range []string{types.DefaultUserServer, types.HiddenUserServer} {
			j := a.norm(cli, types.NewJID(user, server))
			if j.Server != types.DefaultUserServer {
				continue
			}
			if n := a.resolveName(j.String()); !strings.HasPrefix(n, "+") {
				return "@" + n
			}
		}
		return m
	})
}

func (a *App) syncGroupNames() {
	cli := a.client()
	if cli == nil {
		return
	}
	groups, err := cli.GetJoinedGroups(context.Background())
	if err != nil {
		log.Printf("groups: %v", err)
		return
	}
	for _, g := range groups {
		store.PutName(a.db, g.JID.String(), g.Name)
	}
	a.clearNames()
	a.reloadChats()
}

// loadMembers fetches a group's participants once, for @mention suggestions.
func (a *App) loadMembers(chat string) {
	a.mu.Lock()
	_, have := a.members[chat]
	a.mu.Unlock()
	cli := a.client()
	if have || cli == nil || !cli.IsConnected() {
		return
	}
	j, err := types.ParseJID(chat)
	if err != nil {
		return
	}
	info, err := cli.GetGroupInfo(context.Background(), j)
	if err != nil {
		log.Printf("group info: %v", err)
		return
	}
	own := ownJID(cli)
	var ms []Member
	for _, p := range info.Participants {
		pn := p.PhoneNumber
		if pn.IsEmpty() {
			pn = a.norm(cli, p.JID)
		}
		if pn.ToNonAD().String() == own {
			continue
		}
		ms = append(ms, Member{JID: p.JID.ToNonAD().String(), Name: a.resolveName(pn.ToNonAD().String())})
	}
	sort.Slice(ms, func(i, k int) bool {
		// people with real names first, then by name
		pi, pk := strings.HasPrefix(ms[i].Name, "+"), strings.HasPrefix(ms[k].Name, "+")
		if pi != pk {
			return !pi
		}
		return strings.ToLower(ms[i].Name) < strings.ToLower(ms[k].Name)
	})
	a.set(func() { a.members[chat] = ms })
}
