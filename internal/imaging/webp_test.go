package imaging

import (
	"os"
	"path/filepath"
	"testing"
)

// Decodes every sticker the app has downloaded, animated ones included.
func TestDecodeStoredStickers(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("APPDATA"), "wa-lite", "media", "*", "*.webp"))
	more, _ := filepath.Glob(filepath.Join(os.Getenv("APPDATA"), "wa-lite", "media", "*.webp"))
	files = append(files, more...)
	if len(files) == 0 {
		t.Skip("no stickers on disk")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if _, err := DecodeWebP(b); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}
