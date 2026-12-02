package models

import (
	"fmt"
	"strings"
	"time"
)

// Movie statuses.
const (
	MovieStatusPending        = "pending"
	MovieStatusProbing        = "probing"
	MovieStatusNeedsTranscode = "needs_transcode"
	MovieStatusTranscoding    = "transcoding"
	MovieStatusReady          = "ready"
	MovieStatusError          = "error"
)

// Player copy statuses (Movie.PlayerStatus): the 480p rendition made for
// magicboxie-player, stored under <data_dir>/player/<id>.mp4. Empty means
// none has been made yet; every ready movie gets one.
const (
	PlayerStatusPending = "pending"
	PlayerStatusReady   = "ready"
	PlayerStatusError   = "error"
)

type Movie struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	Title             string    `gorm:"not null" json:"title"`
	Year              int       `json:"year"`
	TMDBID            *int      `json:"tmdb_id"`
	Overview          string    `json:"overview"`
	RuntimeMinutes    int       `json:"runtime_minutes"`
	GenresJSON        string    `json:"-"`
	CastJSON          string    `json:"-"`
	PosterPath        string    `json:"poster_path"`
	PosterIsGenerated bool      `json:"poster_is_generated"`
	BackdropPath      string    `json:"backdrop_path"`
	OriginalFilename  string    `gorm:"not null" json:"original_filename"`
	ContentSHA256     string    `gorm:"size:64;index" json:"-"`
	SourceRelpath     string    `gorm:"not null;uniqueIndex" json:"-"` // relpath under movies_dir at time of discovery; kept for scan dedup even after the original file is deleted post-transcode
	PlayableRelpath   string    `json:"-"`
	FileSizeBytes     int64     `json:"file_size_bytes"`
	DurationSeconds   float64   `json:"duration_seconds"`
	VideoCodec        string    `json:"video_codec"`
	AudioCodec        string    `json:"audio_codec"`
	Container         string    `json:"container"`
	Status            string    `gorm:"not null;default:pending" json:"status"`
	NeedsReview       bool      `json:"needs_review"`
	SyncEnabled       bool      `json:"sync_enabled"`
	PlayerStatus      string    `json:"player_status"`
	PlayerVersion     int       `gorm:"not null;default:0" json:"player_version"` // transcode.PlayerCopyVersion the ready copy was made with
	ErrorMessage      string    `json:"error_message,omitempty"`
	AddedAt           time.Time `gorm:"not null;autoCreateTime" json:"added_at"`
	UpdatedAt         time.Time `gorm:"not null;autoUpdateTime" json:"updated_at"`
}

// DownloadFilename names a movie file saved to someone's computer or phone:
// "Title (Year)<suffix><ext>", e.g. "Heat (1995).mp4" or "Heat (1995) 480p.mp4".
// Characters that file systems reject (/ \ : * ? " < > |) and control
// characters become spaces, so the name works on macOS, Windows and iOS.
func (m Movie) DownloadFilename(suffix, ext string) string {
	name := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return ' '
		}
		return r
	}, m.Title)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, ". ")
	if name == "" {
		name = fmt.Sprintf("Movie %d", m.ID)
	}
	if m.Year > 0 {
		name = fmt.Sprintf("%s (%d)", name, m.Year)
	}
	return name + suffix + ext
}
