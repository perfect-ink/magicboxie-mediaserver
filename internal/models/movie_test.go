package models

import "testing"

func TestDownloadFilename(t *testing.T) {
	for _, tc := range []struct {
		movie       Movie
		suffix, ext string
		want        string
	}{
		{Movie{Title: "Heat", Year: 1995}, "", ".mp4", "Heat (1995).mp4"},
		{Movie{Title: "Heat", Year: 1995}, " 480p", ".mp4", "Heat (1995) 480p.mp4"},
		{Movie{Title: "Toy Story"}, "", ".mkv", "Toy Story.mkv"},
		{Movie{Title: `Face/Off: "Director's" Cut?`, Year: 1997}, "", ".mp4", "Face Off Director's Cut (1997).mp4"},
		{Movie{Title: "Amélie", Year: 2001}, "", ".mp4", "Amélie (2001).mp4"},
		{Movie{ID: 7, Title: " ... "}, "", ".mp4", "Movie 7.mp4"},
	} {
		if got := tc.movie.DownloadFilename(tc.suffix, tc.ext); got != tc.want {
			t.Errorf("DownloadFilename(%q, %q) for %q = %q, want %q", tc.suffix, tc.ext, tc.movie.Title, got, tc.want)
		}
	}
}
