package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeStoredStickers(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("APPDATA"), "wa-lite", "media", "*.webp"))
	if len(files) == 0 {
		t.Skip("no stickers on disk")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		img, err := decodeWebP(b)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		t.Logf("%s: %v", filepath.Base(f), img.Bounds())
	}
}
