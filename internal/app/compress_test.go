package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestShrinkVideo(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "büyük video.mp4")
	out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:d=10",
		"-f", "lavfi", "-i", "sine=d=10", "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "8M",
		"-c:a", "aac", "-shortest", src).CombinedOutput()
	if err != nil {
		t.Fatalf("make source: %v: %s", err, out)
	}
	const target = 2_000_000
	data, err := shrinkVideo(src, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || len(data) > target {
		t.Fatalf("got %d bytes, want 1..%d", len(data), target)
	}
	if fi, err := os.Stat(src); err != nil || fi.Size() <= target {
		t.Fatalf("source must be left alone and be larger than the target: %v", err)
	}
}
