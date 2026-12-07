// Package update keeps wa-lite current from the GitHub releases: it finds the
// latest release, downloads and verifies its executable next to the running
// one, and swaps the two (Windows lets a running .exe be renamed, not replaced).
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Version is the running build's release tag, set by CI with
// -ldflags "-X wa-lite/internal/update.Version=v0.1.N". Local builds stay
// "dev" and never update themselves.
var Version = "dev"

// UpdatedFlag marks the first start after an update: the new process waits
// for the old one to exit before claiming the single-instance lock.
const UpdatedFlag = "--updated"

const (
	latestURL = "https://api.github.com/repos/erberkk/wa-lite/releases/latest"
	assetName = "wa-lite.exe"
)

// Release is the newest published build.
type Release struct {
	Tag    string
	URL    string // the executable
	Size   int64
	SumURL string // "<sha256>  wa-lite.exe", when the release carries one
}

var client = &http.Client{Timeout: 10 * time.Minute}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "wa-lite-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

// Latest asks GitHub for the newest release.
func Latest(ctx context.Context) (Release, error) {
	resp, err := get(ctx, latestURL)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	var body struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Release{}, err
	}
	r := Release{Tag: body.Tag}
	for _, a := range body.Assets {
		switch a.Name {
		case assetName:
			r.URL, r.Size = a.URL, a.Size
		case assetName + ".sha256":
			r.SumURL = a.URL
		}
	}
	if r.URL == "" {
		return Release{}, fmt.Errorf("%s has no %s", r.Tag, assetName)
	}
	return r, nil
}

// Newer reports whether tag is a later release than current. A "dev" (or any
// unparsable) current version never updates.
func Newer(tag, current string) bool {
	a, okA := parse(tag)
	b, okB := parse(current)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Download fetches r's executable to dst, checking its size and, when the
// release has one, its SHA-256. Nothing is left at dst unless it verified.
func Download(ctx context.Context, r Release, dst string) error {
	var want string
	if r.SumURL != "" {
		resp, err := get(ctx, r.SumURL)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if f := strings.Fields(string(b)); len(f) > 0 {
			want = strings.ToLower(f[0])
		}
		if len(want) != 64 {
			return errors.New("bad checksum file")
		}
	}

	resp, err := get(ctx, r.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case r.Size > 0 && n != r.Size:
		err = fmt.Errorf("size %d, want %d", n, r.Size)
	case want != "" && hex.EncodeToString(h.Sum(nil)) != want:
		err = errors.New("checksum mismatch")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Swap puts newExe in place of exe, keeping the old one as exe+".old" (removed
// by Cleanup on the next start). On failure exe is left as it was.
func Swap(exe, newExe string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(newExe, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	return nil
}

// Restart starts exe as the updated instance; the caller then quits.
func Restart(exe string) error {
	return exec.Command(exe, UpdatedFlag).Start()
}

// Cleanup removes what an earlier update left next to exe.
func Cleanup(exe string) {
	for _, s := range []string{".old", ".new", ".new.part"} {
		os.Remove(exe + s)
	}
}
