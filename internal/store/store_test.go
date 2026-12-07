package store

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestPaging(t *testing.T) {
	db, reset, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil || reset {
		t.Fatalf("open: %v reset=%v", err, reset)
	}
	t.Cleanup(func() { db.Close() })
	for i := 0; i < 25; i++ {
		Insert(db, Msg{Chat: "a@s.whatsapp.net", ID: fmt.Sprint(i), TS: int64(i), Text: fmt.Sprint("m", i)})
	}
	msgs, more := db.Messages("a@s.whatsapp.net", 10)
	if len(msgs) != 10 || !more {
		t.Fatalf("got %d more=%v", len(msgs), more)
	}
	if msgs[0].ID != "15" || msgs[9].ID != "24" {
		t.Errorf("want newest 10 oldest-first, got %s..%s", msgs[0].ID, msgs[9].ID)
	}
	if _, more := db.Messages("a@s.whatsapp.net", 25); more {
		t.Error("more reported past the end")
	}
	if !Insert(db, Msg{Chat: "b@s.whatsapp.net", ID: "x", TS: 100, Text: "hi", FromMe: true}) {
		t.Fatal("insert b")
	}
	if Insert(db, Msg{Chat: "b@s.whatsapp.net", ID: "x", TS: 100, Text: "hi"}) {
		t.Error("duplicate insert reported as new")
	}
	chats, more := db.Chats(1, false)
	if len(chats) != 1 || !more || chats[0].JID != "b@s.whatsapp.net" || chats[0].LastText != "Sen: hi" {
		t.Errorf("chats = %+v more=%v", chats, more)
	}
}

func TestChatsLastFrom(t *testing.T) {
	db, _, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	g := "1@g.us"
	Insert(db, Msg{Chat: g, ID: "1", TS: 1, Text: "a", Sender: "x@s.whatsapp.net"})
	Insert(db, Msg{Chat: g, ID: "2", TS: 2, Text: "b", Sender: "y@s.whatsapp.net"})
	if c, _ := db.Chats(10, false); len(c) != 1 || c[0].LastFrom != "y@s.whatsapp.net" || c[0].LastText != "b" {
		t.Fatalf("chats = %+v", c)
	}
	Insert(db, Msg{Chat: g, ID: "3", TS: 3, Text: "c", Sender: "me@s.whatsapp.net", FromMe: true})
	if c, _ := db.Chats(10, false); c[0].LastFrom != "" || c[0].LastText != "Sen: c" {
		t.Fatalf("own last message: %+v", c[0])
	}
}

func TestRaiseAckNeverLowers(t *testing.T) {
	db, _, _ := Open(filepath.Join(t.TempDir(), "app.db"))
	t.Cleanup(func() { db.Close() })
	Insert(db, Msg{Chat: "c", ID: "1", TS: 1, Text: "x", FromMe: true})
	db.RaiseAck("c", []string{"1"}, AckRead)
	db.RaiseAck("c", []string{"1"}, AckDelivered)
	msgs, _ := db.Messages("c", 1)
	if msgs[0].Ack != AckRead {
		t.Errorf("ack = %d", msgs[0].Ack)
	}
}
