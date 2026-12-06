package main

import (
	"database/sql"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Chat is one row of the sidebar.
type Chat struct {
	JID      string
	Name     string // resolved display name
	LastTS   int64
	LastText string
	Unread   int
}

const (
	stateOK      = 0
	stateSending = 1
	stateFailed  = 2
)

// Msg is one stored message.
type Msg struct {
	ID         string
	Chat       string // normalized (phone-number) JID
	ChatRaw    string // JID as WhatsApp sent it (may be @lid), needed for read receipts
	Sender     string
	SenderRaw  string
	SenderName string // resolved at load time, not stored
	FromMe     bool
	TS         int64
	Text       string // body, or caption for media
	Read       bool
	State      int

	Ack      int    // own messages: 0 unknown, 1 sent, 2 delivered, 3 read
	Kind     string // "" text, image, video, audio, voice, doc, sticker, deleted
	Raw      []byte // marshaled waE2E.Message for media, used to download later (not loaded in lists)
	Thumb    []byte // small embedded JPEG preview
	W, H     int
	FileName string
	Size     int64
	Mime     string
	Local    string // file on disk, if sent from here or downloaded
}

type DB struct{ *sql.DB }

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

const schemaVersion = 3

const schema = `
CREATE TABLE IF NOT EXISTS chats(
	jid TEXT PRIMARY KEY,
	last_ts INTEGER NOT NULL DEFAULT 0,
	last_text TEXT NOT NULL DEFAULT '',
	unread INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS messages(
	chat TEXT NOT NULL,
	id TEXT NOT NULL,
	chat_raw TEXT NOT NULL DEFAULT '',
	sender TEXT NOT NULL DEFAULT '',
	sender_raw TEXT NOT NULL DEFAULT '',
	from_me INTEGER NOT NULL DEFAULT 0,
	ts INTEGER NOT NULL,
	text TEXT NOT NULL DEFAULT '',
	read INTEGER NOT NULL DEFAULT 0,
	state INTEGER NOT NULL DEFAULT 0,
	kind TEXT NOT NULL DEFAULT '',
	raw BLOB,
	thumb BLOB,
	w INTEGER NOT NULL DEFAULT 0,
	h INTEGER NOT NULL DEFAULT 0,
	file_name TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	mime TEXT NOT NULL DEFAULT '',
	local TEXT NOT NULL DEFAULT '',
	ack INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(chat, id)
);
CREATE INDEX IF NOT EXISTS messages_chat_ts ON messages(chat, ts);
CREATE TABLE IF NOT EXISTS names(
	jid TEXT PRIMARY KEY,
	name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS avatars(
	jid TEXT PRIMARY KEY,
	pic_id TEXT NOT NULL DEFAULT '',
	fetched INTEGER NOT NULL DEFAULT 0
);
`

// openDB opens app.db. reset reports that an older layout was found and wiped,
// in which case the WhatsApp session must be re-linked to get the history again.
func openDB(path string) (d *DB, reset bool, err error) {
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, err
	}
	db.SetMaxOpenConns(1)
	var ver int
	db.QueryRow(`PRAGMA user_version`).Scan(&ver)
	if ver == 2 { // v3 only adds delivery/read state; keep the data
		db.Exec(`ALTER TABLE messages ADD COLUMN ack INTEGER NOT NULL DEFAULT 0`)
		ver = schemaVersion
	}
	if ver != schemaVersion {
		var n int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='messages'`).Scan(&n)
		reset = n > 0
		db.Exec(`DROP TABLE IF EXISTS messages; DROP TABLE IF EXISTS chats; DROP TABLE IF EXISTS avatars;`)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, false, err
	}
	db.Exec(`PRAGMA user_version = 3`)
	return &DB{db}, reset, nil
}

// insertMsg stores a message and bumps the chat's last message. Reports whether it was new.
func insertMsg(x execer, m Msg) bool {
	res, err := x.Exec(`INSERT OR IGNORE INTO messages(chat,id,chat_raw,sender,sender_raw,from_me,ts,text,read,state,
		kind,raw,thumb,w,h,file_name,size,mime,local,ack) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.Chat, m.ID, m.ChatRaw, m.Sender, m.SenderRaw, m.FromMe, m.TS, m.Text, m.Read, m.State,
		m.Kind, m.Raw, m.Thumb, m.W, m.H, m.FileName, m.Size, m.Mime, m.Local, m.Ack)
	if err != nil {
		logf("insert msg: %v", err)
		return false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false
	}
	_, err = x.Exec(`INSERT INTO chats(jid,last_ts,last_text) VALUES(?,?,?)
		ON CONFLICT(jid) DO UPDATE SET last_ts=excluded.last_ts, last_text=excluded.last_text
		WHERE excluded.last_ts >= chats.last_ts`, m.Chat, m.TS, preview(m))
	if err != nil {
		logf("upsert chat: %v", err)
	}
	return true
}

var kindLabel = map[string]string{
	"viewonce": "Tek gösterimlik medya",
	"image":    "Fotoğraf", "video": "Video", "audio": "Ses", "voice": "Sesli mesaj",
	"doc": "Dosya", "sticker": "Çıkartma", "deleted": "Bu mesaj silindi",
}

func preview(m Msg) string {
	t := m.Text
	if m.Kind == "doc" && m.FileName != "" && t == "" {
		t = m.FileName
	}
	if l, ok := kindLabel[m.Kind]; ok {
		if t != "" && m.Kind != "deleted" {
			t = l + " · " + t
		} else {
			t = l
		}
	}
	if m.FromMe {
		return "Sen: " + t
	}
	return t
}

func (d *DB) refreshPreview(chat string) {
	var m Msg
	err := d.QueryRow(`SELECT from_me,text,kind,file_name FROM messages WHERE chat=? ORDER BY ts DESC, rowid DESC LIMIT 1`, chat).
		Scan(&m.FromMe, &m.Text, &m.Kind, &m.FileName)
	if err == nil {
		d.Exec(`UPDATE chats SET last_text=? WHERE jid=?`, preview(m), chat)
	}
}

func (d *DB) setText(chat, id, text string) {
	d.Exec(`UPDATE messages SET text=? WHERE chat=? AND id=?`, text, chat, id)
	d.refreshPreview(chat)
}

func (d *DB) setDeleted(chat, id string) {
	d.Exec(`UPDATE messages SET text='', kind='deleted', raw=NULL, thumb=NULL WHERE chat=? AND id=?`, chat, id)
	d.refreshPreview(chat)
}

func (d *DB) setState(chat, id string, state int) {
	d.Exec(`UPDATE messages SET state=? WHERE chat=? AND id=?`, state, chat, id)
}

func (d *DB) setLocal(chat, id, path string) {
	d.Exec(`UPDATE messages SET local=? WHERE chat=? AND id=?`, path, chat, id)
}

func (d *DB) raw(chat, id string) []byte {
	var b []byte
	d.QueryRow(`SELECT raw FROM messages WHERE chat=? AND id=?`, chat, id).Scan(&b)
	return b
}

func (d *DB) addUnread(chat string, n int) {
	d.Exec(`UPDATE chats SET unread=unread+? WHERE jid=?`, n, chat)
}

func setUnread(x execer, chat string, n int) {
	x.Exec(`UPDATE chats SET unread=? WHERE jid=?`, n, chat)
}

func putName(x execer, jid, name string) {
	if name == "" {
		return
	}
	x.Exec(`INSERT INTO names(jid,name) VALUES(?,?) ON CONFLICT(jid) DO UPDATE SET name=excluded.name`, jid, name)
}

func (d *DB) getName(jid string) string {
	var n string
	d.QueryRow(`SELECT name FROM names WHERE jid=?`, jid).Scan(&n)
	return n
}

func (d *DB) chats() []Chat {
	rows, err := d.Query(`SELECT jid,last_ts,last_text,unread FROM chats ORDER BY last_ts DESC`)
	if err != nil {
		logf("chats: %v", err)
		return nil
	}
	defer rows.Close()
	var out []Chat
	for rows.Next() {
		var c Chat
		if rows.Scan(&c.JID, &c.LastTS, &c.LastText, &c.Unread) == nil {
			out = append(out, c)
		}
	}
	return out
}

func (d *DB) messages(chat string, limit int) []Msg {
	rows, err := d.Query(`SELECT id,chat_raw,sender,sender_raw,from_me,ts,text,read,state,
		kind,thumb,w,h,file_name,size,mime,local,ack FROM messages
		WHERE chat=? ORDER BY ts DESC, rowid DESC LIMIT ?`, chat, limit)
	if err != nil {
		logf("messages: %v", err)
		return nil
	}
	defer rows.Close()
	var out []Msg
	for rows.Next() {
		m := Msg{Chat: chat}
		if rows.Scan(&m.ID, &m.ChatRaw, &m.Sender, &m.SenderRaw, &m.FromMe, &m.TS, &m.Text, &m.Read, &m.State,
			&m.Kind, &m.Thumb, &m.W, &m.H, &m.FileName, &m.Size, &m.Mime, &m.Local, &m.Ack) == nil {
			out = append(out, m)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (d *DB) unreadIncoming(chat string) []Msg {
	rows, err := d.Query(`SELECT id,chat_raw,sender_raw FROM messages
		WHERE chat=? AND from_me=0 AND read=0 ORDER BY ts DESC LIMIT 200`, chat)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Msg
	for rows.Next() {
		m := Msg{Chat: chat}
		if rows.Scan(&m.ID, &m.ChatRaw, &m.SenderRaw) == nil {
			out = append(out, m)
		}
	}
	return out
}

func (d *DB) markReadLocal(chat string) {
	d.Exec(`UPDATE messages SET read=1 WHERE chat=? AND read=0`, chat)
	d.Exec(`UPDATE chats SET unread=0 WHERE jid=?`, chat)
}

func (d *DB) avatarInfo(jid string) (picID string, fetched int64) {
	d.QueryRow(`SELECT pic_id,fetched FROM avatars WHERE jid=?`, jid).Scan(&picID, &fetched)
	return
}

func (d *DB) setAvatar(jid, picID string, fetched int64) {
	d.Exec(`INSERT INTO avatars(jid,pic_id,fetched) VALUES(?,?,?)
		ON CONFLICT(jid) DO UPDATE SET pic_id=excluded.pic_id, fetched=excluded.fetched`, jid, picID, fetched)
}

// raiseAck moves own messages forward to at least level (never back).
func (d *DB) raiseAck(chat string, ids []string, level int) {
	for _, id := range ids {
		d.Exec(`UPDATE messages SET ack=? WHERE chat=? AND id=? AND from_me=1 AND ack<?`, level, chat, id, level)
	}
}
