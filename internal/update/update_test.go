package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		tag, cur string
		want     bool
	}{
		{"v0.1.10", "v0.1.9", true}, // numeric, not string, order
		{"v0.1.9", "v0.1.10", false},
		{"v0.1.5", "v0.1.5", false},
		{"v0.2.0", "v0.1.99", true},
		{"v0.1.5", "dev", false}, // local builds never update
		{"garbage", "v0.1.1", false},
	} {
		if got := Newer(c.tag, c.cur); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.tag, c.cur, got)
		}
	}
}

func TestDownloadVerifies(t *testing.T) {
	exe := []byte("new executable")
	sum := sha256.Sum256(exe)
	good := hex.EncodeToString(sum[:]) + "  wa-lite.exe\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exe":
			w.Write(exe)
		case "/good":
			w.Write([]byte(good))
		case "/bad":
			w.Write([]byte(hex.EncodeToString(make([]byte, 32))))
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	ctx := context.Background()

	dst := filepath.Join(dir, "ok.exe")
	if err := Download(ctx, Release{URL: srv.URL + "/exe", Size: int64(len(exe)), SumURL: srv.URL + "/good"}, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != string(exe) {
		t.Fatalf("got %q", b)
	}

	for name, r := range map[string]Release{
		"checksum": {URL: srv.URL + "/exe", SumURL: srv.URL + "/bad"},
		"size":     {URL: srv.URL + "/exe", Size: 3},
	} {
		dst := filepath.Join(dir, name+".exe")
		if err := Download(ctx, r, dst); err == nil {
			t.Errorf("%s: bad download accepted", name)
		}
		if _, err := os.Stat(dst); err == nil {
			t.Errorf("%s: unverified file left behind", name)
		}
		if _, err := os.Stat(dst + ".part"); err == nil {
			t.Errorf("%s: partial file left behind", name)
		}
	}
}

func TestSwapAndCleanup(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "wa-lite.exe")
	os.WriteFile(exe, []byte("old"), 0o700)
	os.WriteFile(exe+".new", []byte("new"), 0o700)
	if err := Swap(exe, exe+".new"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("exe = %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Errorf("old = %q", b)
	}
	Cleanup(exe)
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Error("old not removed")
	}

	// a missing download leaves the running exe in place
	if err := Swap(exe, exe+".new"); err == nil {
		t.Error("swap without a new file succeeded")
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("exe after failed swap = %q", b)
	}
}
