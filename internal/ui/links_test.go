package ui

import "testing"

func TestSplitLinks(t *testing.T) {
	cases := []struct {
		in   string
		urls []string
	}{
		{"no links here", nil},
		{"bak https://example.com/a.", []string{"https://example.com/a"}},
		{"(www.example.com)", []string{"https://www.example.com"}},
		{"https://en.wikipedia.org/wiki/Go_(programming_language) ok", []string{"https://en.wikipedia.org/wiki/Go_(programming_language)"}},
	}
	for _, c := range cases {
		var got []string
		for _, p := range splitLinks(c.in) {
			if p.url != "" {
				got = append(got, p.url)
			}
		}
		if len(got) != len(c.urls) {
			t.Fatalf("%q: got %v, want %v", c.in, got, c.urls)
		}
		for i := range got {
			if got[i] != c.urls[i] {
				t.Errorf("%q: got %q, want %q", c.in, got[i], c.urls[i])
			}
		}
	}
}

func TestResolveMentions(t *testing.T) {
	u := &UI{mention: newMention()}
	u.mention.picked = map[string]string{"@Ali Veli": "905551112233@s.whatsapp.net", "@Gone": "1@lid"}
	text, jids := u.resolveMentions("selam @Ali Veli nasılsın")
	if text != "selam @905551112233 nasılsın" {
		t.Errorf("text = %q", text)
	}
	if len(jids) != 1 || jids[0] != "905551112233@s.whatsapp.net" {
		t.Errorf("jids = %v", jids)
	}
}
