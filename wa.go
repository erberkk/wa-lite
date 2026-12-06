package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

const (
	stConnecting = "Bağlanıyor"
	stOnline     = "Bağlı"
	stOffline    = "Bağlantı yok"
)

type App struct {
	w         *app.Window
	db        *DB
	container *sqlstore.Container

	mu       sync.Mutex
	cli      *whatsmeow.Client
	loggedIn bool
	ready    bool
	status   string
	qr       string
	err      string
	toast    string
	chats    []Chat
	selected string
	msgs     []Msg
	focused  bool
	marking  map[string]bool
	attach   []string // files picked for the open chat, sent with the next Enter
	busy     map[string]bool
	hwnd     uintptr
	presence map[string]Presence

	nameMu    sync.Mutex
	nameCache map[string]string
}

// Snapshot is what the UI draws from; copied under the lock once per frame.
type Snapshot struct {
	Ready, LoggedIn bool
	Status, QR, Err string
	Toast           string
	Chats           []Chat
	Selected        string
	Msgs            []Msg
	Attach          []string
	Busy            map[string]bool
	Presence        Presence // of the open chat
}

// Presence is what we know about a contact right now.
type Presence struct {
	Online   bool
	LastSeen time.Time
	Typing   string // who is typing ("" for the contact in a DM); empty when nobody
	TypingAt time.Time
}

func newApp() *App {
	return &App{status: stConnecting, nameCache: map[string]string{}, marking: map[string]bool{},
		busy: map[string]bool{}, presence: map[string]Presence{}, focused: true}
}

func (a *App) snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	busy := make(map[string]bool, len(a.busy))
	for k, v := range a.busy {
		busy[k] = v
	}
	pr := a.presence[a.selected]
	if pr.Typing != "" || !pr.TypingAt.IsZero() {
		if time.Since(pr.TypingAt) > 20*time.Second { // missed "paused"
			pr.Typing, pr.TypingAt = "", time.Time{}
		}
	}
	return Snapshot{a.ready, a.loggedIn, a.status, a.qr, a.err, a.toast, a.chats, a.selected, a.msgs,
		append([]string(nil), a.attach...), busy, pr}
}

func (a *App) invalidate() {
	if a.w != nil {
		a.w.Invalidate()
	}
}

func (a *App) set(f func()) {
	a.mu.Lock()
	f()
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) showToast(s string) {
	a.set(func() { a.toast = s })
	time.AfterFunc(3*time.Second, func() {
		a.set(func() {
			if a.toast == s {
				a.toast = ""
			}
		})
	})
}

func dataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	dir := filepath.Join(base, "wa-lite")
	os.MkdirAll(dir, 0o700)
	return dir
}

func (a *App) start() {
	ctx := context.Background()
	dir := dataDir()
	db, reset, err := openDB(filepath.Join(dir, "app.db"))
	if err != nil {
		a.set(func() { a.err = "Veritabanı açılamadı: " + err.Error() })
		return
	}
	a.db = db
	if reset {
		// The old layout had no media data; re-linking makes the phone send the history again.
		os.Remove(filepath.Join(dir, "wa.db"))
		os.Remove(filepath.Join(dir, "wa.db-wal"))
		os.Remove(filepath.Join(dir, "wa.db-shm"))
	}

	store.SetOSInfo("wa-lite", [3]uint32{1, 0, 0})
	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_DESKTOP.Enum()

	dsn := "file:" + filepath.ToSlash(filepath.Join(dir, "wa.db")) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	a.container, err = sqlstore.New(ctx, "sqlite", dsn, waLogger{})
	if err != nil {
		a.set(func() { a.err = "Oturum deposu açılamadı: " + err.Error() })
		return
	}
	a.reloadChats()
	a.connect()
}

func (a *App) connect() {
	ctx := context.Background()
	dev, err := a.container.GetFirstDevice(ctx)
	if err != nil {
		a.set(func() { a.err = "Cihaz yüklenemedi: " + err.Error() })
		return
	}
	cli := whatsmeow.NewClient(dev, waLogger{})
	cli.AddEventHandler(a.onEvent)
	loggedIn := dev.ID != nil
	a.set(func() {
		a.cli = cli
		a.loggedIn = loggedIn
		a.ready = true
		a.status = stConnecting
		a.qr = ""
	})

	if loggedIn {
		if err := cli.Connect(); err != nil {
			logf("connect: %v", err)
			a.set(func() { a.status = stOffline })
		}
		return
	}

	qrChan, err := cli.GetQRChannel(ctx)
	if err != nil {
		logf("qr channel: %v", err)
		return
	}
	if err := cli.Connect(); err != nil {
		logf("connect: %v", err)
		a.set(func() { a.status = stOffline })
		return
	}
	for item := range qrChan {
		switch item.Event {
		case "code":
			code := item.Code
			a.set(func() { a.qr = code })
		case "success":
			a.set(func() { a.qr = ""; a.loggedIn = true })
			return
		default:
			logf("qr: %s %v", item.Event, item.Error)
			cli.Disconnect()
			time.Sleep(time.Second)
			go a.connect()
			return
		}
	}
}

func (a *App) client() *whatsmeow.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cli
}

func (a *App) shutdown() {
	if c := a.client(); c != nil {
		c.Disconnect()
	}
}

func (a *App) onEvent(evt any) {
	switch v := evt.(type) {
	case *events.Connected:
		a.set(func() { a.status = stOnline })
		go a.syncGroupNames()
		go a.updateAvailability()
	case *events.Presence:
		jid := a.norm(a.client(), v.From).String()
		a.set(func() {
			p := a.presence[jid]
			p.Online = !v.Unavailable
			if !v.LastSeen.IsZero() {
				p.LastSeen = v.LastSeen
			}
			a.presence[jid] = p
		})
	case *events.ChatPresence:
		cli := a.client()
		chat := a.norm(cli, v.Chat).String()
		who := ""
		if v.IsGroup {
			who = a.resolveName(a.norm(cli, v.Sender).String())
		}
		a.set(func() {
			p := a.presence[chat]
			if v.State == types.ChatPresenceComposing {
				p.Typing, p.TypingAt = "x"+who, time.Now()
			} else {
				p.Typing, p.TypingAt = "", time.Time{}
			}
			a.presence[chat] = p
		})
		time.AfterFunc(21*time.Second, a.invalidate)
	case *events.Receipt:
		if v.Type == types.ReceiptTypeSender || v.Type == types.ReceiptTypeReadSelf {
			break
		}
		cli := a.client()
		chat := a.norm(cli, v.Chat)
		level := 2
		if v.Type == types.ReceiptTypeRead || v.Type == types.ReceiptTypePlayed {
			level = 3
			if chat.Server == types.GroupServer {
				level = 2 // one reader in a group is not "read"; keep it honest
			}
		} else if v.Type != types.ReceiptTypeDelivered {
			break
		}
		a.db.raiseAck(chat.String(), v.MessageIDs, level)
		a.refresh(chat.String())
	case *events.UndecryptableMessage:
		if v.IsUnavailable && v.UnavailableType == events.UnavailableTypeViewOnce {
			a.insertViewOnce(v.Info)
		}
	case *events.Disconnected, *events.StreamReplaced, *events.KeepAliveTimeout:
		a.set(func() { a.status = stOffline })
	case *events.KeepAliveRestored:
		a.set(func() { a.status = stOnline })
	case *events.LoggedOut:
		cli := a.client()
		go func() {
			cli.Disconnect()
			if cli.Store.ID != nil {
				cli.Store.Delete(context.Background())
			}
			a.connect()
		}()
	case *events.Message:
		a.handleMessage(v, true)
	case *events.HistorySync:
		a.handleHistory(v)
	case *events.PushName, *events.Contact, *events.BusinessName:
		a.clearNames()
		a.reloadChats()
	case *events.Picture:
		a.db.setAvatar(a.norm(a.client(), v.JID).String(), "", 0) // force a refetch
		avatarChanged(a.norm(a.client(), v.JID).String())
		a.invalidate()
	case *events.GroupInfo:
		if v.Name != nil {
			putName(a.db, v.JID.String(), v.Name.Name)
			a.clearNames()
			a.reloadChats()
		}
	}
}

// norm maps hidden (@lid) user ids to phone-number JIDs so one person is one chat.
func (a *App) norm(cli *whatsmeow.Client, j types.JID) types.JID {
	j = j.ToNonAD()
	if j.Server == types.HiddenUserServer && cli != nil {
		if pn, err := cli.Store.LIDs.GetPNForLID(context.Background(), j); err == nil && !pn.IsEmpty() {
			return pn.ToNonAD()
		}
	}
	return j
}

func skipChat(j types.JID) bool {
	return j.IsEmpty() || j.Server == types.BroadcastServer || j.Server == types.NewsletterServer
}

// rawMedia stores the message without its embedded thumbnail (kept in its own column).
func rawMedia(m *waE2E.Message) []byte {
	c := proto.Clone(m).(*waE2E.Message)
	if x := c.GetImageMessage(); x != nil {
		x.JPEGThumbnail = nil
	}
	if x := c.GetVideoMessage(); x != nil {
		x.JPEGThumbnail = nil
	}
	if x := c.GetDocumentMessage(); x != nil {
		x.JPEGThumbnail = nil
	}
	b, _ := proto.Marshal(c)
	return b
}

// fillContent copies text or media fields of m into out. Reports false for things we don't show.
func fillContent(m *waE2E.Message, out *Msg) bool {
	if m == nil {
		return false
	}
	if t := m.GetConversation(); t != "" {
		out.Text = t
		return true
	}
	if x := m.GetExtendedTextMessage(); x != nil {
		out.Text = x.GetText()
		return out.Text != ""
	}
	if x := m.GetImageMessage(); x != nil {
		out.Kind, out.Text, out.Thumb = "image", x.GetCaption(), x.GetJPEGThumbnail()
		out.W, out.H, out.Mime, out.Size = int(x.GetWidth()), int(x.GetHeight()), x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetVideoMessage(); x != nil {
		out.Kind, out.Text, out.Thumb = "video", x.GetCaption(), x.GetJPEGThumbnail()
		out.W, out.H, out.Mime, out.Size = int(x.GetWidth()), int(x.GetHeight()), x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetAudioMessage(); x != nil {
		out.Kind = "audio"
		if x.GetPTT() {
			out.Kind = "voice"
		}
		out.Mime, out.Size = x.GetMimetype(), int64(x.GetFileLength())
		out.W = int(x.GetSeconds()) // duration, reused column
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetDocumentMessage(); x != nil {
		out.Kind, out.Text = "doc", x.GetCaption()
		out.FileName = firstNonEmpty(x.GetFileName(), x.GetTitle(), "Dosya")
		out.Mime, out.Size = x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetStickerMessage(); x != nil {
		out.Kind = "sticker"
		out.W, out.H, out.Mime = int(x.GetWidth()), int(x.GetHeight()), x.GetMimetype()
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetContactMessage(); x != nil {
		out.Text = "Kişi: " + x.GetDisplayName()
		return true
	}
	if m.GetLocationMessage() != nil || m.GetLiveLocationMessage() != nil {
		out.Text = "Konum paylaşıldı"
		return true
	}
	return false
}

func (a *App) toMsg(cli *whatsmeow.Client, evt *events.Message, live bool) (Msg, bool) {
	info := evt.Info
	chat := a.norm(cli, info.Chat)
	if skipChat(chat) {
		return Msg{}, false
	}
	m := Msg{
		ID:        info.ID,
		Chat:      chat.String(),
		ChatRaw:   info.Chat.ToNonAD().String(),
		Sender:    a.norm(cli, info.Sender).String(),
		SenderRaw: info.Sender.ToNonAD().String(),
		FromMe:    info.IsFromMe,
		TS:        info.Timestamp.Unix(),
		Read:      info.IsFromMe || !live,
	}
	if evt.IsViewOnce {
		// WhatsApp only lets the phone open these; we just note that one arrived.
		m.Kind = "viewonce"
		return m, true
	}
	if !fillContent(evt.Message, &m) {
		return Msg{}, false
	}
	if m.FromMe && evt.SourceWebMsg != nil {
		switch st := evt.SourceWebMsg.GetStatus(); {
		case st >= 4:
			m.Ack = 3
		case st == 3:
			m.Ack = 2
		case st == 2:
			m.Ack = 1
		}
	}
	if m.Kind == "" && strings.TrimSpace(m.Text) == "" {
		return Msg{}, false
	}
	return m, true
}

func (a *App) handleMessage(evt *events.Message, live bool) {
	cli := a.client()
	if pm := evt.Message.GetProtocolMessage(); pm != nil {
		chat := a.norm(cli, evt.Info.Chat).String()
		id := pm.GetKey().GetID()
		switch pm.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			a.db.setDeleted(chat, id)
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			var tmp Msg
			if fillContent(pm.GetEditedMessage(), &tmp) && tmp.Kind == "" {
				a.db.setText(chat, id, tmp.Text)
			}
		default:
			return
		}
		a.refresh(chat)
		return
	}
	m, ok := a.toMsg(cli, evt, live)
	if !ok || !insertMsg(a.db, m) {
		return
	}
	if m.FromMe {
		a.db.markReadLocal(m.Chat) // answered from another device: the chat is read
	} else {
		a.db.addUnread(m.Chat, 1)
	}
	a.refresh(m.Chat)
}

func (a *App) handleHistory(evt *events.HistorySync) {
	cli := a.client()
	data := evt.Data
	tx, err := a.db.Begin()
	if err != nil {
		logf("history tx: %v", err)
		return
	}
	for _, pn := range data.GetPushnames() {
		if j, err := types.ParseJID(pn.GetID()); err == nil {
			putName(tx, a.norm(cli, j).String(), pn.GetPushname())
		}
	}
	for _, conv := range data.GetConversations() {
		raw, err := types.ParseJID(conv.GetID())
		if err != nil {
			continue
		}
		chat := a.norm(cli, raw)
		if skipChat(chat) {
			continue
		}
		if chat.Server == types.GroupServer {
			putName(tx, chat.String(), firstNonEmpty(conv.GetName(), conv.GetDisplayName()))
		}
		found := false
		for _, hm := range conv.GetMessages() {
			evt, err := cli.ParseWebMessage(raw, hm.GetMessage())
			if err != nil {
				continue
			}
			if m, ok := a.toMsg(cli, evt, false); ok && insertMsg(tx, m) {
				found = true
			}
		}
		if found {
			setUnread(tx, chat.String(), int(conv.GetUnreadCount()))
		}
	}
	if err := tx.Commit(); err != nil {
		logf("history commit: %v", err)
	}
	evt.Data = nil
	a.clearNames()
	a.refresh("")
	go debug.FreeOSMemory() // history blobs are large and short-lived
}

func (a *App) insertViewOnce(info types.MessageInfo) {
	cli := a.client()
	chat := a.norm(cli, info.Chat)
	if skipChat(chat) {
		return
	}
	m := Msg{ID: info.ID, Chat: chat.String(), ChatRaw: info.Chat.ToNonAD().String(),
		Sender: a.norm(cli, info.Sender).String(), SenderRaw: info.Sender.ToNonAD().String(),
		FromMe: info.IsFromMe, TS: info.Timestamp.Unix(), Read: info.IsFromMe, Kind: "viewonce"}
	if insertMsg(a.db, m) && !m.FromMe {
		a.db.addUnread(m.Chat, 1)
	}
	a.refresh(m.Chat)
}

// updateAvailability mirrors WhatsApp Web: "online" while the window has focus.
// Contacts' presence is only delivered to us while we are available.
func (a *App) updateAvailability() {
	cli := a.client()
	if cli == nil || !cli.IsConnected() || cli.Store.PushName == "" {
		return
	}
	state := types.PresenceUnavailable
	if a.isFocused() {
		state = types.PresenceAvailable
	}
	if err := cli.SendPresence(context.Background(), state); err != nil {
		logf("presence: %v", err)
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
			logf("subscribe presence: %v", err)
		}
	}
}

func (a *App) syncGroupNames() {
	cli := a.client()
	if cli == nil {
		return
	}
	groups, err := cli.GetJoinedGroups(context.Background())
	if err != nil {
		logf("groups: %v", err)
		return
	}
	for _, g := range groups {
		putName(a.db, g.JID.String(), g.Name)
	}
	a.clearNames()
	a.reloadChats()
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

func (a *App) clearNames() {
	a.nameMu.Lock()
	a.nameCache = map[string]string{}
	a.nameMu.Unlock()
}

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
	if name == "" {
		name = a.db.getName(jidStr)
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

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// refresh reloads the sidebar and, if chat is open (or chat is ""), its messages.
func (a *App) refresh(chat string) {
	a.reloadChats()
	a.mu.Lock()
	sel := a.selected
	a.mu.Unlock()
	if sel != "" && (chat == "" || chat == sel) {
		a.loadMessages(sel)
	}
}

func (a *App) reloadChats() {
	if a.db == nil {
		return
	}
	chats := a.db.chats()
	for i := range chats {
		chats[i].Name = a.resolveName(chats[i].JID)
	}
	a.set(func() { a.chats = chats })
}

func (a *App) loadMessages(chat string) {
	msgs := a.db.messages(chat, 400)
	isGroup := strings.HasSuffix(chat, "@"+types.GroupServer)
	for i := range msgs {
		if isGroup && !msgs[i].FromMe {
			msgs[i].SenderName = a.resolveName(msgs[i].Sender)
		}
		if strings.Contains(msgs[i].Text, "@") {
			msgs[i].Text = a.nameMentions(msgs[i].Text)
		}
	}
	a.set(func() {
		if a.selected == chat {
			a.msgs = msgs
		}
	})
}

func (a *App) selectChat(chat string) {
	a.set(func() { a.selected = chat; a.msgs = nil; a.err = ""; a.attach = nil })
	a.loadMessages(chat)
	go a.subscribePresence(chat)
}

// markRead sends read receipts for the open chat; called while the window is focused.
func (a *App) markRead(chat string) {
	a.mu.Lock()
	if a.marking[chat] {
		a.mu.Unlock()
		return
	}
	a.marking[chat] = true
	cli := a.cli
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.marking, chat); a.mu.Unlock() }()

	pending := a.db.unreadIncoming(chat)
	a.db.markReadLocal(chat)
	a.reloadChats()
	if cli == nil || !cli.IsConnected() || len(pending) == 0 {
		return
	}
	type key struct{ chat, sender string }
	groups := map[key][]types.MessageID{}
	for _, m := range pending {
		k := key{m.ChatRaw, ""}
		if strings.HasSuffix(m.ChatRaw, "@"+types.GroupServer) {
			k.sender = m.SenderRaw
		}
		groups[k] = append(groups[k], m.ID)
	}
	for k, ids := range groups {
		cj, err := types.ParseJID(k.chat)
		if err != nil {
			continue
		}
		var sj types.JID
		if k.sender != "" {
			sj, _ = types.ParseJID(k.sender)
		}
		if err := cli.MarkRead(context.Background(), ids, time.Now(), cj, sj); err != nil {
			logf("mark read: %v", err)
		}
	}
}

func (a *App) ownJID(cli *whatsmeow.Client) string {
	if cli.Store.ID != nil {
		return cli.Store.ID.ToNonAD().String()
	}
	return ""
}

func (a *App) send(chat, text string) {
	cli := a.client()
	if cli == nil || !cli.IsConnected() {
		a.set(func() { a.err = "Bağlantı yok, mesaj gönderilemedi." })
		return
	}
	to, err := types.ParseJID(chat)
	if err != nil {
		return
	}
	id := cli.GenerateMessageID()
	own := a.ownJID(cli)
	insertMsg(a.db, Msg{ID: id, Chat: chat, ChatRaw: chat, Sender: own, SenderRaw: own, FromMe: true,
		TS: time.Now().Unix(), Text: text, Read: true, State: stateSending})
	a.db.markReadLocal(chat)
	a.refresh(chat)

	_, err = cli.SendMessage(context.Background(), to, &waE2E.Message{Conversation: proto.String(text)},
		whatsmeow.SendRequestExtra{ID: id})
	a.finishSend(chat, id, err)
}

func (a *App) finishSend(chat, id string, err error) {
	if err != nil {
		logf("send: %v", err)
		a.db.setState(chat, id, stateFailed)
		a.set(func() { a.err = "Gönderilemedi: " + err.Error() })
	} else {
		a.db.setState(chat, id, stateOK)
		a.db.raiseAck(chat, []string{id}, 1)
	}
	a.refresh(chat)
}

// ---- logging ----

var logFile *os.File

func logf(format string, args ...any) {
	if logFile == nil {
		return
	}
	fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

type waLogger struct{ module string }

func (l waLogger) Errorf(msg string, args ...any) {
	logf("[%s ERR] "+msg, append([]any{l.module}, args...)...)
}
func (l waLogger) Warnf(msg string, args ...any) {
	logf("[%s WARN] "+msg, append([]any{l.module}, args...)...)
}
func (waLogger) Infof(string, ...any)             {}
func (waLogger) Debugf(string, ...any)            {}
func (l waLogger) Sub(module string) waLog.Logger { return waLogger{module: l.module + "/" + module} }
