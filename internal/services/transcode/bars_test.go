package transcode

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastCropTakesTheFinalSuggestion(t *testing.T) {
	log := "[Parsed_cropdetect_0] x1:0 x2:1919 y1:142 y2:937 w:1920 h:784 x:0 y:148 pts:0 t:0 limit:0.09 crop=1920:784:0:148\n" +
		"[Parsed_cropdetect_0] x1:0 x2:1919 y1:140 y2:939 w:1920 h:800 x:0 y:140 pts:1 t:0 limit:0.09 crop=1920:800:0:140\n"
	if b, ok := lastCrop(log); !ok || b != (cropBox{1920, 800, 0, 140}) {
		t.Errorf("lastCrop = %+v, %v", b, ok)
	}
	if _, ok := lastCrop("crop=-1904:-1072:1912:1080"); ok {
		t.Error("an all-black sample should give no box")
	}
	if _, ok := lastCrop("no suggestions here"); ok {
		t.Error("no crop= line should give no box")
	}
}

func TestBarCrop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		boxes []cropBox
		want  string
	}{
		{"letterboxed scope movie", []cropBox{{1920, 800, 0, 140}}, "crop=1920:800:0:140"},
		{"pillarboxed 4:3 show", []cropBox{{1440, 1080, 240, 0}}, "crop=1440:1080:240:0"},
		{"dark scene can't cut the picture", []cropBox{{1920, 800, 0, 140}, {1600, 600, 160, 240}}, "crop=1920:800:0:140"},
		{"bright scene widens it", []cropBox{{1600, 600, 160, 240}, {1920, 1080, 0, 0}}, ""},
		{"thin bars left alone", []cropBox{{1920, 1072, 0, 4}}, ""},
		{"mostly black title card", []cropBox{{600, 200, 660, 440}}, ""},
		{"no samples", nil, ""},
	} {
		if got := barCrop(tc.boxes, 1920, 1080); got != tc.want {
			t.Errorf("%s: barCrop = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPlayerCopyDropsBakedInBars(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	for _, tc := range []struct{ name, picture, pad, want string }{
		{"scope movie letterboxed in 16:9", "1920x800", "1920:1080:0:140", "720x300"},
		{"4:3 show pillarboxed in 16:9", "1440x1080", "1920:1080:240:0", "640x480"},
		{"no bars", "1920x1080", "1920:1080:0:0", "720x406"},
	} {
		dir := t.TempDir()
		src, out := filepath.Join(dir, "src.mp4"), filepath.Join(dir, "out.mp4")
		if b, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s="+tc.picture+":r=24:d=3",
			"-vf", "pad="+tc.pad+":black", "-pix_fmt", "yuv420p", src).CombinedOutput(); err != nil {
			t.Fatalf("making source: %v: %s", err, b)
		}
		crop := detectBars(context.Background(), src)
		args := append([]string{"-loglevel", "error", "-i", src}, PlayerFFmpegArgs(crop)...)
		if b, err := exec.Command("ffmpeg", append(args, out)...).CombinedOutput(); err != nil {
			t.Fatalf("encoding: %v: %s", err, b)
		}
		b, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
			"-show_entries", "stream=width,height", "-of", "csv=p=0:s=x", out).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(b)); got != tc.want {
			t.Errorf("%s: copy is %s (crop %q), want %s", tc.name, got, crop, tc.want)
		}
	}
}
