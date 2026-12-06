package app

import (
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"wa-lite/internal/store"
)

// rawMedia keeps the message for later download, minus its embedded thumbnail
// (stored in its own column).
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

// fillContent copies the text or media fields of m into out. It reports false
// for message types the client does not show (reactions, polls, ...).
func fillContent(m *waE2E.Message, out *store.Msg) bool {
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
		out.Kind, out.Text, out.Thumb = store.KindImage, x.GetCaption(), x.GetJPEGThumbnail()
		out.W, out.H, out.Mime, out.Size = int(x.GetWidth()), int(x.GetHeight()), x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetVideoMessage(); x != nil {
		out.Kind, out.Text, out.Thumb = store.KindVideo, x.GetCaption(), x.GetJPEGThumbnail()
		out.W, out.H, out.Mime, out.Size = int(x.GetWidth()), int(x.GetHeight()), x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetAudioMessage(); x != nil {
		out.Kind = store.KindAudio
		if x.GetPTT() {
			out.Kind = store.KindVoice
		}
		out.Mime, out.Size = x.GetMimetype(), int64(x.GetFileLength())
		out.W = int(x.GetSeconds())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetDocumentMessage(); x != nil {
		out.Kind, out.Text = store.KindDoc, x.GetCaption()
		out.FileName = firstNonEmpty(x.GetFileName(), x.GetTitle(), "Dosya")
		out.Mime, out.Size = x.GetMimetype(), int64(x.GetFileLength())
		out.Raw = rawMedia(m)
		return true
	}
	if x := m.GetStickerMessage(); x != nil {
		out.Kind = store.KindSticker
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

// toMsg converts a whatsmeow message event into a cache row.
// live is false for history-sync messages (already read on the phone).
func (a *App) toMsg(cli *whatsmeow.Client, evt *events.Message, live bool) (store.Msg, bool) {
	info := evt.Info
	chat := a.norm(cli, info.Chat)
	if skipChat(chat) {
		return store.Msg{}, false
	}
	m := store.Msg{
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
		m.Kind = store.KindViewOnce
		return m, true
	}
	if !fillContent(evt.Message, &m) {
		return store.Msg{}, false
	}
	if m.FromMe && evt.SourceWebMsg != nil {
		m.Ack = ackFromStatus(evt.SourceWebMsg.GetStatus())
	}
	if m.Kind == store.KindText && strings.TrimSpace(m.Text) == "" {
		return store.Msg{}, false
	}
	return m, true
}

func ackFromStatus(st waWeb.WebMessageInfo_Status) int {
	switch {
	case st >= waWeb.WebMessageInfo_READ:
		return store.AckRead
	case st == waWeb.WebMessageInfo_DELIVERY_ACK:
		return store.AckDelivered
	case st == waWeb.WebMessageInfo_SERVER_ACK:
		return store.AckSent
	}
	return store.AckUnknown
}
