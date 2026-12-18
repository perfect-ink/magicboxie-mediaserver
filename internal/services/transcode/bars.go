package transcode

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"magicboxie/internal/services/media"
)

// Black bars baked into a source file (a 2.39:1 movie stored letterboxed in
// a 16:9 frame, or a 4:3 show pillarboxed in one) would otherwise be kept in
// the player copy, and the car's 4:3 screen then adds its own bars around
// them: a small picture boxed in black on every side. detectBars finds those
// baked-in bars so the copy can drop them. It only removes black; the
// picture itself is never cropped.

// barSamples is how many points through the movie cropdetect looks at, and
// barSampleFrames how many frames at each. Sampling several scenes and
// keeping the largest picture area any of them shows means one dark scene
// can't make it cut into the picture.
const (
	barSamples      = 5
	barSampleFrames = 30
)

// minBarFraction is the least a bar pair must take of the frame (on either
// axis) before it is removed, so encoder edge noise or a few dark pixel
// rows don't trigger a crop.
const minBarFraction = 0.02

type cropBox struct{ W, H, X, Y int }

var cropdetectRe = regexp.MustCompile(`crop=(-?\d+):(-?\d+):(\d+):(\d+)`)

// lastCrop returns the final crop= suggestion in cropdetect's log output.
// With reset=0 it covers every frame sampled. Ok is false when there is none
// or the frames were all black (cropdetect then reports a negative size).
func lastCrop(log string) (cropBox, bool) {
	m := cropdetectRe.FindAllStringSubmatch(log, -1)
	if len(m) == 0 {
		return cropBox{}, false
	}
	last := m[len(m)-1]
	var v [4]int
	for i := range v {
		v[i], _ = strconv.Atoi(last[i+1])
	}
	b := cropBox{v[0], v[1], v[2], v[3]}
	return b, b.W > 0 && b.H > 0
}

// barCrop merges the per-sample boxes (their union: the most picture any
// sample showed) and returns an ffmpeg crop filter that removes the bars
// around it in a width x height frame, or "" when there are none worth
// removing.
func barCrop(boxes []cropBox, width, height int) string {
	if len(boxes) == 0 || width <= 0 || height <= 0 {
		return ""
	}
	x0, y0, x1, y1 := width, height, 0, 0
	for _, b := range boxes {
		x0, y0 = min(x0, b.X), min(y0, b.Y)
		x1, y1 = max(x1, b.X+b.W), max(y1, b.Y+b.H)
	}
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, width), min(y1, height)
	w, h := (x1-x0)&^1, (y1-y0)&^1 // even, for 4:2:0
	if w <= 0 || h <= 0 {
		return ""
	}
	// Leave it alone if the bars are too thin to matter, or if what's left
	// is too small to be a real picture area (a mostly-black title card).
	if float64(width-w) < minBarFraction*float64(width) && float64(height-h) < minBarFraction*float64(height) {
		return ""
	}
	if w*2 < width || h*2 < height {
		return ""
	}
	return fmt.Sprintf("crop=%d:%d:%d:%d", w, h, x0&^1, y0&^1)
}

// detectBars samples the source and returns the crop filter that removes
// its baked-in black bars, or "" if it has none (or detection failed, in
// which case the copy simply keeps the whole frame).
func detectBars(ctx context.Context, srcPath string) string {
	info, err := media.Probe(ctx, srcPath)
	if err != nil || info.Width <= 0 || info.Height <= 0 {
		return ""
	}
	duration := info.DurationSeconds
	var boxes []cropBox
	for i := 0; i < barSamples; i++ {
		at := 0.0
		if duration > 0 {
			at = duration * float64(i+1) / float64(barSamples+1)
		}
		sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		out, err := exec.CommandContext(sctx, "ffmpeg", "-hide_banner", "-nostats",
			"-ss", strconv.FormatFloat(at, 'f', 2, 64), "-i", srcPath,
			"-map", "0:v:0", "-frames:v", strconv.Itoa(barSampleFrames),
			"-vf", "cropdetect=limit=24:round=2:reset=0", "-f", "null", "-").CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		if b, ok := lastCrop(string(out)); ok {
			boxes = append(boxes, b)
		}
	}
	return barCrop(boxes, info.Width, info.Height)
}
