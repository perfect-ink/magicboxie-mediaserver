package transcode

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"magicboxie/internal/db"
	"magicboxie/internal/models"
)

func TestSweepRemakesPlayerCopiesFromOlderVersions(t *testing.T) {
	gdb, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stale := models.Movie{Title: "Moana", OriginalFilename: "a.mkv", SourceRelpath: "a.mkv",
		Status: models.MovieStatusReady, PlayerStatus: models.PlayerStatusReady, PlayerVersion: PlayerCopyVersion - 1}
	current := models.Movie{Title: "Up", OriginalFilename: "b.mkv", SourceRelpath: "b.mkv",
		Status: models.MovieStatusReady, PlayerStatus: models.PlayerStatusReady, PlayerVersion: PlayerCopyVersion}
	gdb.Create(&stale)
	gdb.Create(&current)

	m := NewManager(gdb, t.TempDir(), t.TempDir(), "veryfast", 23, 1, nil)
	m.sweepPlayerCopies()

	gdb.First(&stale, stale.ID)
	gdb.First(&current, current.ID)
	var queued int64
	gdb.Model(&models.Job{}).Where("movie_id = ? AND type = ?", stale.ID, models.JobTypePlayerTranscode).Count(&queued)
	if queued != 1 {
		t.Errorf("stale copy has %d re-make jobs, want 1", queued)
	}
	// The old copy stays downloadable until the new one replaces it.
	if stale.PlayerStatus != models.PlayerStatusReady || stale.PlayerVersion != PlayerCopyVersion-1 {
		t.Errorf("stale copy = %q v%d while re-made, want ready v%d", stale.PlayerStatus, stale.PlayerVersion, PlayerCopyVersion-1)
	}
	m.sweepPlayerCopies()
	gdb.Model(&models.Job{}).Where("movie_id = ? AND type = ?", stale.ID, models.JobTypePlayerTranscode).Count(&queued)
	if queued != 1 {
		t.Errorf("a second sweep queued %d re-make jobs, want still 1", queued)
	}
	if current.PlayerStatus != models.PlayerStatusReady {
		t.Errorf("current copy status = %q, want ready", current.PlayerStatus)
	}
}

func TestPlayerCopyFitsThePlayerScreen(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	for _, tc := range []struct{ src, sar, want string }{
		{"1920x800", "1", "720x342"},    // 2.39:1 scope, sides trimmed
		{"1920x1080", "1", "720x460"},   // 16:9, sides trimmed
		{"1440x1080", "1", "640x480"},   // 4:3
		{"640x360", "1", "562x360"},     // never upscaled, only trimmed
		{"1080x1920", "1", "270x480"},   // portrait
		{"720x480", "32/27", "720x462"}, // anamorphic 16:9 DVD
		{"720x480", "8/9", "640x480"},   // 4:3 DVD
		{"1440x1080", "4/3", "720x460"}, // anamorphic HDV 16:9
		{"720x576", "64/45", "720x462"}, // anamorphic 16:9 PAL DVD
	} {
		dir := t.TempDir()
		src, out := filepath.Join(dir, "src.mp4"), filepath.Join(dir, "out.mp4")
		if b, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s="+tc.src+":r=24",
			"-vf", "setsar="+tc.sar, "-t", "0.2", src).CombinedOutput(); err != nil {
			t.Fatalf("making source: %v: %s", err, b)
		}
		args := append([]string{"-loglevel", "error", "-i", src}, PlayerFFmpegArgs("")...)
		if b, err := exec.Command("ffmpeg", append(args, out)...).CombinedOutput(); err != nil {
			t.Fatalf("encoding %s: %v: %s", tc.src, err, b)
		}
		b, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
			"-show_entries", "stream=width,height,sample_aspect_ratio", "-of", "csv=p=0:s=x", out).Output()
		if err != nil {
			t.Fatal(err)
		}
		// Square pixels (1:1, or N/A when unset) so the shape never relies on a player honoring the SAR.
		got := strings.TrimSpace(string(b))
		if got != tc.want+"x1:1" && got != tc.want+"xN/A" {
			t.Errorf("%s (SAR %s) -> %s, want %s with square pixels", tc.src, tc.sar, got, tc.want)
		}
	}
}

func TestCopiesForThePlayerGoBeforeTheBacklog(t *testing.T) {
	gdb, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	backlog := models.Movie{Title: "Moana", OriginalFilename: "a.mkv", SourceRelpath: "a.mkv", Status: models.MovieStatusReady}
	later := models.Movie{Title: "Up", OriginalFilename: "b.mkv", SourceRelpath: "b.mkv", Status: models.MovieStatusReady}
	synced := models.Movie{Title: "Cars", OriginalFilename: "c.mkv", SourceRelpath: "c.mkv", Status: models.MovieStatusReady, SyncEnabled: true}
	gdb.Create(&backlog)
	gdb.Create(&later)
	gdb.Create(&synced)

	m := NewManager(gdb, t.TempDir(), t.TempDir(), "veryfast", 23, 1, nil)
	m.EnqueuePlayer(backlog.ID)
	m.EnqueuePlayer(later.ID)
	m.EnqueuePlayer(synced.ID)
	// Marked for the player after its copy was already in the backlog.
	gdb.Model(&later).Update("sync_enabled", true)
	m.EnqueuePlayer(later.ID)

	m.Enqueue(100)
	checkOrder(t, m, synced.ID, later.ID, 100, backlog.ID)
}

func checkOrder(t *testing.T, m *Manager, ids ...uint) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for i, id := range ids {
		job, ok := m.next(ctx)
		if !ok || job.movieID != id {
			t.Fatalf("job %d: got %+v, ok=%v, want movie %d", i, job, ok, id)
		}
	}
	for i := range m.pending {
		if m.pending[i].Len() != 0 {
			t.Fatalf("duplicate jobs left in queue %d", i)
		}
	}
}

func TestRestorePrioritizesSelectedCopiesOverInterruptedTranscodes(t *testing.T) {
	gdb, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	full := models.Movie{Title: "Full", SourceRelpath: "full.mkv", Status: models.MovieStatusTranscoding}
	background := models.Movie{Title: "Background", SourceRelpath: "bg.mp4", Status: models.MovieStatusReady}
	selected := models.Movie{Title: "Selected", SourceRelpath: "sync.mp4", Status: models.MovieStatusReady, SyncEnabled: true}
	for _, movie := range []*models.Movie{&full, &background, &selected} {
		if err := gdb.Create(movie).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, job := range []models.Job{
		{MovieID: full.ID, Type: models.JobTypeTranscode, Status: models.JobStatusRunning},
		{MovieID: background.ID, Type: models.JobTypePlayerTranscode, Status: models.JobStatusQueued},
		{MovieID: selected.ID, Type: models.JobTypePlayerTranscode, Status: models.JobStatusQueued},
	} {
		if err := gdb.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(gdb, t.TempDir(), t.TempDir(), "veryfast", 23, 1, nil)
	m.restoreQueue()
	checkOrder(t, m, selected.ID, full.ID, background.ID)
}

func TestSweepRestoresOldCopiesLeftPending(t *testing.T) {
	gdb, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	withFile := models.Movie{Title: "Moana", OriginalFilename: "a.mkv", SourceRelpath: "a.mkv",
		Status: models.MovieStatusReady, PlayerStatus: models.PlayerStatusPending, PlayerVersion: PlayerCopyVersion - 1}
	neverMade := models.Movie{Title: "Up", OriginalFilename: "b.mkv", SourceRelpath: "b.mkv",
		Status: models.MovieStatusReady, PlayerStatus: models.PlayerStatusPending}
	gdb.Create(&withFile)
	gdb.Create(&neverMade)
	if err := os.MkdirAll(filepath.Join(dataDir, "player"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(PlayerCopyPath(dataDir, withFile.ID), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(gdb, t.TempDir(), dataDir, "veryfast", 23, 1, nil)
	m.sweepPlayerCopies()

	gdb.First(&withFile, withFile.ID)
	gdb.First(&neverMade, neverMade.ID)
	if withFile.PlayerStatus != models.PlayerStatusReady {
		t.Errorf("old copy on disk = %q, want ready again (re-made in the background)", withFile.PlayerStatus)
	}
	if neverMade.PlayerStatus != models.PlayerStatusPending {
		t.Errorf("never-made copy = %q, want pending", neverMade.PlayerStatus)
	}
}
