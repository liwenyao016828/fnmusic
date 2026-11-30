package liveversion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"fn-lx-player/pkg/dirwalk"
	"fn-lx-player/pkg/namefmt"
	"fn-lx-player/pkg/nas"
	"fn-lx-player/pkg/tags"
)

func scanFixtureRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FN_ALLOWED_ROOTS", root)
	oldOrder := namefmt.Current()
	t.Cleanup(func() { namefmt.Set(oldOrder) })
	namefmt.Set(namefmt.ArtistTitle)
	return root
}

func writeMP3Fixture(t *testing.T, path string, meta tags.Metadata) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// A single MPEG-1 Layer III frame, with optional real ID3 metadata.
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	if err := os.WriteFile(path, frame, 0o644); err != nil {
		t.Fatal(err)
	}
	if !meta.IsEmpty() {
		if _, err := tags.Write(path, meta); err != nil {
			t.Fatal(err)
		}
	}
}

func writeScanFixture(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanUsesTagsAlbumAndFilenameEvidence(t *testing.T) {
	root := scanFixtureRoot(t)
	writeMP3Fixture(t, filepath.Join(root, "01.mp3"), tags.Metadata{Title: "夜曲 (Part II)（現場版）", Artist: "歌手", Album: "巡演选集"})
	writeMP3Fixture(t, filepath.Join(root, "nested", "02.mp3"), tags.Metadata{Title: "青花瓷", Artist: "歌手", Album: "2007世界巡迴演唱會"})
	writeMP3Fixture(t, filepath.Join(root, "歌手 - 晴天 [Live].mp3"), tags.Metadata{Title: "晴天", Album: "专辑"})
	writeMP3Fixture(t, filepath.Join(root, "歌手 - 第四首 (Live) (Part II).mp3"), tags.Metadata{Title: "曲名与文件名不符"})
	writeMP3Fixture(t, filepath.Join(root, "歌手 - Wrong Song (Live).mp3"), tags.Metadata{Title: "Other Song"})
	writeMP3Fixture(t, filepath.Join(root, "Alive.mp3"), tags.Metadata{Title: "Alive", Album: "Liverpool"})
	writeMP3Fixture(t, filepath.Join(root, ".hidden (Live).mp3"), tags.Metadata{})
	writeMP3Fixture(t, filepath.Join(root, ".hidden-dir", "Hidden (Live).mp3"), tags.Metadata{})
	writeMP3Fixture(t, filepath.Join(root, "@eaDir", "Excluded (Live).mp3"), tags.Metadata{})
	writeScanFixture(t, filepath.Join(root, "歌手 - 彩虹 - Live.wav"), []byte("RIFF\x04\x00\x00\x00WAVE"))
	writeScanFixture(t, filepath.Join(root, "sidecar.txt"), []byte("Song (Live)"))

	result, err := Scan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if result.Dir != filepath.ToSlash(root) || result.Scanned != 7 || result.Truncated || result.SkippedUnreadable != 0 {
		t.Fatalf("unexpected scan accounting %+v", result)
	}
	want := []struct{ title, base, detail string }{
		{"夜曲 (Part II)（現場版）", "夜曲 (Part II)", "标题："},
		{"青花瓷", "青花瓷", "专辑："},
		{"彩虹 - Live", "彩虹", "文件名："},
		{"晴天", "晴天", "文件名："},
	}
	if len(result.Tracks) != len(want) {
		t.Fatalf("got %+v, want %d tracks", result.Tracks, len(want))
	}
	for i, track := range result.Tracks {
		if track.Title != want[i].title || track.BaseTitle != want[i].base || !strings.HasPrefix(track.Detail, want[i].detail) ||
			track.Artist != "歌手" || track.Size <= 0 || !strings.HasPrefix(track.Path, filepath.ToSlash(root)+"/") {
			t.Errorf("track %d = %+v, want %+v", i, track, want[i])
		}
	}
}

func TestInspectPathAndTypeGuards(t *testing.T) {
	root := scanFixtureRoot(t)
	outside := filepath.Join(t.TempDir(), "Outside (Live).mp3")
	outside, err := filepath.Abs(outside)
	if err != nil {
		t.Fatal(err)
	}
	writeMP3Fixture(t, outside, tags.Metadata{})
	in := filepath.Join(root, "Singer - Song (Live).mp3")
	writeMP3Fixture(t, in, tags.Metadata{})
	plain := filepath.Join(root, "Song.mp3")
	writeMP3Fixture(t, plain, tags.Metadata{})
	text := filepath.Join(root, "Song (Live).txt")
	writeScanFixture(t, text, []byte("text"))
	dir := filepath.Join(root, "Directory (Live).mp3")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link, safeLink := filepath.Join(root, "escape.mp3"), filepath.Join(root, "inside.mp3")
	for dest, target := range map[string]string{link: outside, safeLink: in} {
		if err := os.Symlink(target, dest); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	for _, tc := range []struct {
		path string
		want error
	}{
		{"relative (Live).mp3", nas.ErrPathNotAbsolute}, {outside, nas.ErrPathForbidden},
		{link, nas.ErrPathForbidden}, {text, nas.ErrPathNotAudio}, {dir, ErrNotRegular}, {plain, ErrNoLiveMarker},
	} {
		if track, info, err := Inspect(tc.path); !errors.Is(err, tc.want) || track != (Track{}) || info != nil {
			t.Errorf("Inspect(%q) = %+v, %v, %v; want %v", tc.path, track, info, err, tc.want)
		}
	}
	track, info, err := Inspect(safeLink)
	if err != nil {
		t.Fatal(err)
	}
	origInfo, err := os.Stat(in)
	if err != nil {
		t.Fatal(err)
	}
	if track.Path != filepath.ToSlash(in) || track.BaseTitle != "Song" || !os.SameFile(info, origInfo) || track.Size != origInfo.Size() {
		t.Fatalf("Inspect returned incorrect path or file identity: %+v, %v", track, info)
	}
	result, err := Scan(context.Background(), root)
	if err != nil || result.Truncated || result.Scanned != 2 || !reflect.DeepEqual(result.Tracks, []Track{track}) {
		t.Fatalf("Scan followed a symlink or counted it in the scan: %+v, %v", result, err)
	}
	if _, err := Scan(context.Background(), in); !errors.Is(err, ErrNotDirectory) {
		t.Fatalf("Scan(file): %v", err)
	}
}

func TestFilenameOnlyLiveSuffixDoesNotInventArtist(t *testing.T) {
	root := scanFixtureRoot(t)
	path := filepath.Join(root, "Song - Live.mp3")
	writeMP3Fixture(t, path, tags.Metadata{})
	track, _, err := Inspect(path)
	if err != nil || track.BaseTitle != "Song" || track.Artist != "" || track.Detail != "文件名：Live" {
		t.Fatalf("a bare title must not be parsed as an artist credit: %+v, %v", track, err)
	}
}

func TestScanReportsUnreadableDepthAndCancellation(t *testing.T) {
	root := scanFixtureRoot(t)
	bad := filepath.Join(root, "corrupt.flac")
	writeScanFixture(t, bad, []byte("fLaC"))
	deep := root
	for i := 0; i <= dirwalk.DefaultMaxDepth; i++ {
		deep = filepath.Join(deep, "deep")
	}
	writeMP3Fixture(t, filepath.Join(deep, "Deep (Live).mp3"), tags.Metadata{})
	result, err := Scan(context.Background(), root)
	if err != nil || !result.Truncated || result.SkippedUnreadable != 1 || result.Scanned != 1 || len(result.Tracks) != 0 {
		t.Fatalf("incomplete scan should report its gaps: %+v, %v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = Scan(ctx, root)
	if !errors.Is(err, context.Canceled) || !result.Truncated || result.Scanned != 0 {
		t.Fatalf("canceled scan: %+v, %v", result, err)
	}
}

func TestScanReportsTrackLimit(t *testing.T) {
	root := scanFixtureRoot(t)
	for i := 0; i <= maxLiveTracks; i++ {
		writeMP3Fixture(t, filepath.Join(root, fmt.Sprintf("Singer - Song %d (Live).mp3", i)), tags.Metadata{})
	}
	result, err := Scan(context.Background(), root)
	if err != nil || !result.Truncated || result.Scanned != maxLiveTracks || len(result.Tracks) != maxLiveTracks {
		t.Fatalf("expected bounded scan, got %d scanned, %d tracks, truncated=%v, err=%v", result.Scanned, len(result.Tracks), result.Truncated, err)
	}
}
