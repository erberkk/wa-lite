package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// WhatsApp answers 413 to a video over its size limit: 187 MB has gone through,
// 223 MB has not. Larger videos are re-encoded to videoTarget before upload.
const (
	videoLimit  = 185_000_000
	videoTarget = 170_000_000
	audioRate   = 128_000
)

// hidden runs a console tool without flashing a window.
func hidden(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Output()
}

// shrinkVideo re-encodes the video at path to an MP4 of at most target bytes.
// It needs ffmpeg and ffprobe.
func shrinkVideo(path string, target int) ([]byte, error) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("ffmpeg yok")
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, errors.New("ffprobe yok")
	}
	out, err := hidden(probe, "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return nil, fmt.Errorf("süre okunamadı: %w", err)
	}
	dur, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || dur <= 0 {
		return nil, errors.New("süre okunamadı")
	}
	// Leave a margin for the container and the encoder overshooting.
	video := int(float64(target)*8*0.92/dur) - audioRate
	if video < 100_000 {
		return nil, errors.New("video bu boyuta sığmayacak kadar uzun")
	}
	dir, err := os.MkdirTemp("", "wa-lite-video-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "out.mp4")
	rate := strconv.Itoa(video)
	if _, err := hidden(ff, "-v", "error", "-i", path, "-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-b:v", rate, "-maxrate", rate, "-bufsize", strconv.Itoa(video*2),
		"-c:a", "aac", "-b:a", strconv.Itoa(audioRate), "-movflags", "+faststart", dst); err != nil {
		return nil, fmt.Errorf("sıkıştırılamadı: %w", err)
	}
	data, err := os.ReadFile(dst)
	if err == nil && len(data) > target {
		err = errors.New("sıkıştırılan video hâlâ çok büyük")
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}
