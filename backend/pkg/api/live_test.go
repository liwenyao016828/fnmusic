package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fn-lx-player/pkg/audioprobe"
	"fn-lx-player/pkg/backenddl"
	"fn-lx-player/pkg/downloader"
	"fn-lx-player/pkg/liveversion"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

func liveFixture(t *testing.T, name string) livePreview {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FN_ALLOWED_ROOTS", root)
	path := filepath.Join(root, name)
	writeLiveFixture(t, path, liveWAV(34))
	file, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := audioprobe.Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	return livePreview{path: path, file: file, before: before}
}

func liveWAV(seconds int) []byte {
	const rate, byteRate = 8000, 16000
	dataSize := seconds * byteRate
	body := make([]byte, 44+dataSize)
	copy(body[0:4], "RIFF")
	binary.LittleEndian.PutUint32(body[4:8], uint32(len(body)-8))
	copy(body[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(body[16:20], 16)
	binary.LittleEndian.PutUint16(body[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(body[22:24], 1) // Mono
	binary.LittleEndian.PutUint32(body[24:28], rate)
	binary.LittleEndian.PutUint32(body[28:32], byteRate)
	binary.LittleEndian.PutUint16(body[32:34], 2)
	binary.LittleEndian.PutUint16(body[34:36], 16)
	copy(body[36:40], "data")
	binary.LittleEndian.PutUint32(body[40:44], uint32(dataSize))
	return body
}

func writeLiveFixture(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertLiveBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, want) {
		t.Fatalf("%s: got %d bytes (%v), want %d unchanged bytes", path, len(body), err, len(want))
	}
}

func stagedLiveFixture(t *testing.T, filename string, body []byte) func(context.Context, downloader.SongPayload, string) (*downloader.SongResult, error) {
	t.Helper()
	return func(_ context.Context, _ downloader.SongPayload, stageDir string) (*downloader.SongResult, error) {
		path := filepath.Join(stageDir, filename)
		writeLiveFixture(t, path, body)
		return &downloader.SongResult{Status: "success", Path: path}, nil
	}
}

func assertNoLiveStage(t *testing.T, parent string) {
	t.Helper()
	stages, err := filepath.Glob(filepath.Join(parent, ".live-replace-*"))
	if err != nil || len(stages) > 0 {
		t.Fatalf("staging directories remain: %v (%v)", stages, err)
	}
}

func TestReplaceLiveFileKeepsTheExactRecordingRecoverable(t *testing.T) {
	preview := liveFixture(t, "Singer - Song (Live).wav")
	dir := filepath.Dir(preview.path)
	sibling := filepath.Join(dir, "Singer - Song (Live).flac")
	lyrics := filepath.Join(dir, "Singer - Song.lrc")
	writeLiveFixture(t, sibling, []byte("other file with the same stem as the source"))
	writeLiveFixture(t, lyrics, []byte("timing for a different recording"))
	result, err := replaceLiveFile(context.Background(), preview, downloader.SongPayload{Duration: 30, Quality: "flac"},
		stagedLiveFixture(t, "Singer - Song.wav", liveWAV(30)))
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Path != filepath.Join(dir, "Singer - Song (原版).wav") ||
		result.Before.DurationSec != 34 || result.After.DurationSec != 30 ||
		filepath.Dir(filepath.Dir(result.BackupPath)) != filepath.Join(dir, ".tidy_trash") {
		t.Fatalf("unexpected replacement: %+v", result)
	}
	if _, err := os.Stat(preview.path); !os.IsNotExist(err) {
		t.Fatalf("old path still exists: %v", err)
	}
	assertLiveBytes(t, result.BackupPath, liveWAV(34))
	assertLiveBytes(t, result.Path, liveWAV(30))
	assertLiveBytes(t, sibling, []byte("other file with the same stem as the source"))
	assertLiveBytes(t, lyrics, []byte("timing for a different recording"))
	assertNoLiveStage(t, dir)
}

func TestReplaceLiveFileSameFilenameStillBacksUpOriginal(t *testing.T) {
	preview := liveFixture(t, "Singer - Song.wav")
	result, err := replaceLiveFile(context.Background(), preview, downloader.SongPayload{Duration: 30},
		stagedLiveFixture(t, "Singer - Song.wav", liveWAV(30)))
	if err != nil || !result.OK || result.Path != preview.path {
		t.Fatalf("unexpected replacement: %+v (%v)", result, err)
	}
	assertLiveBytes(t, result.BackupPath, liveWAV(34))
	assertLiveBytes(t, preview.path, liveWAV(30))
}

func TestReplaceLiveFileFailureNeverPublishesARecording(t *testing.T) {
	for _, scenario := range []string{"failed download", "wrong duration", "occupied filename", "source changed", "symlinked backup", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			preview := liveFixture(t, "Singer - Song (Live).wav")
			dir := filepath.Dir(preview.path)
			final := filepath.Join(dir, "Singer - Song.wav")
			original := liveWAV(34)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stage := stagedLiveFixture(t, filepath.Base(final), liveWAV(30))
			var expectedErr error
			switch scenario {
			case "failed download":
				stage = func(_ context.Context, _ downloader.SongPayload, stageDir string) (*downloader.SongResult, error) {
					writeLiveFixture(t, filepath.Join(stageDir, "partial.part"), []byte("partial"))
					return nil, errors.New("interrupted")
				}
			case "wrong duration":
				stage = stagedLiveFixture(t, filepath.Base(final), liveWAV(4))
			case "occupied filename":
				writeLiveFixture(t, final, []byte("existing studio file"))
				expectedErr = errLiveCollision
			case "source changed":
				original = []byte("new contents written while download was in progress")
				normalStage := stage
				stage = func(ctx context.Context, song downloader.SongPayload, stageDir string) (*downloader.SongResult, error) {
					writeLiveFixture(t, preview.path, original)
					return normalStage(ctx, song, stageDir)
				}
				expectedErr = errLiveChanged
			case "symlinked backup":
				outside := t.TempDir()
				if err := os.Symlink(outside, filepath.Join(dir, ".tidy_trash")); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if found, err := os.ReadDir(outside); err != nil || len(found) != 0 {
						t.Errorf("unapproved backup dir changed: %v (%v)", found, err)
					}
				})
			case "canceled":
				normalStage := stage
				stage = func(ctx context.Context, song downloader.SongPayload, stageDir string) (*downloader.SongResult, error) {
					cancel()
					return normalStage(ctx, song, stageDir)
				}
				expectedErr = context.Canceled
			}
			out, err := replaceLiveFile(ctx, preview, downloader.SongPayload{Duration: 30}, stage)
			if out.OK || err == nil || (expectedErr != nil && !errors.Is(err, expectedErr)) {
				t.Fatalf("unexpected result: %+v (%v), want failure %v", out, err, expectedErr)
			}
			assertLiveBytes(t, preview.path, original)
			if scenario == "occupied filename" {
				assertLiveBytes(t, final, []byte("existing studio file"))
			} else if _, err := os.Stat(final); !os.IsNotExist(err) {
				t.Fatalf("studio file published after failure: %v", err)
			}
			assertNoLiveStage(t, dir)
		})
	}
}

func TestLiveScanAPIReportsAuthorizedLiveFiles(t *testing.T) {
	preview := liveFixture(t, "Singer - Song (Live).wav")
	dir := filepath.Dir(preview.path)
	writeLiveFixture(t, filepath.Join(dir, "Singer - Song.wav"), liveWAV(30))
	s := &Server{}
	request := func(path string) *httptest.ResponseRecorder {
		args, _ := json.Marshal(map[string]string{"dir": path})
		rec := httptest.NewRecorder()
		s.handleLiveScan(rec, httptest.NewRequest(http.MethodPost, "/api/library/live/scan", bytes.NewReader(args)))
		return rec
	}
	rec := request(dir)
	var reply struct {
		Code int                    `json:"code"`
		Data liveversion.ScanResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || rec.Code != 200 || reply.Code != 200 ||
		len(reply.Data.Tracks) != 1 || reply.Data.Tracks[0].Path != preview.path || reply.Data.Tracks[0].BaseTitle != "Song" {
		t.Fatalf("unexpected scan response: %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if rec := request(t.TempDir()); rec.Code != http.StatusForbidden {
		t.Fatalf("unapproved directory status: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLiveReplaceAPIRequiresPreviewBoundToFileAndCandidate(t *testing.T) {
	preview := liveFixture(t, "Singer - Song (Live).wav")
	preview.candidates = []liveCandidate{{UnifiedSong: search.UnifiedSong{Source: "wy", Songmid: "12"}, Verified: true}}
	s := &Server{downloader: &downloader.Downloader{}, backendCfg: backenddl.FetcherConfig{Pool: &online.Pool{}}}
	revision, err := s.livePreviews.issue(preview)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct {
		name string
		req  map[string]string
		want int
	}{
		{"other target", map[string]string{"path": preview.path + ".other", "revision": revision, "platform": "wy", "platform_id": "12"}, 409},
		{"other candidate", map[string]string{"path": preview.path, "revision": revision, "platform": "wy", "platform_id": "13"}, 400},
		{"arbitrary media URL", map[string]string{"path": preview.path, "revision": revision, "platform": "wy", "platform_id": "12", "url": "https://example.test/track"}, 400},
		{"missing preview", map[string]string{"path": preview.path, "platform": "wy", "platform_id": "12"}, 409},
	} {
		t.Run(request.name, func(t *testing.T) {
			args, _ := json.Marshal(request.req)
			rec := httptest.NewRecorder()
			s.handleLiveReplace(rec, httptest.NewRequest(http.MethodPost, "/api/library/live/replace", bytes.NewReader(args)))
			if rec.Code != request.want {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body.String(), request.want)
			}
			assertLiveBytes(t, preview.path, liveWAV(34))
		})
	}
}

func TestFindLiveReleasesUsesOriginalCreditFromTheNativeCatalog(t *testing.T) {
	track := liveversion.Track{Title: "Song (Live)", BaseTitle: "Song", Artist: "Performer"}
	var queries []string
	list, err := findLiveReleases(context.Background(), track, func(_ context.Context, keyword string) ([]search.UnifiedSong, error) {
		queries = append(queries, keyword)
		if keyword == "Song Performer" {
			return []search.UnifiedSong{{Source: "wy", Songmid: "10", Name: "Song (Live)", Singer: "Performer", Duration: 240,
				VersionType: "cover", OriginalArtist: "First Singer"}}, nil
		}
		return []search.UnifiedSong{
			{Source: "wy", Songmid: "11", Name: "Song", Singer: "Another Singer", Duration: 180, VersionType: "original"},
			{Source: "wy", Songmid: "12", Name: "Song", Singer: "First Singer", Duration: 190, VersionType: "original"},
		}, nil
	})
	if err != nil || len(list) != 1 || list[0].Songmid != "12" || strings.Join(queries, ",") != "Song Performer,Song" {
		t.Fatalf("unexpected original candidates: %+v (%v), queries %v", list, err, queries)
	}
}

func TestMergeLiveCandidatesKeepsVerifiedFirstAndDedupes(t *testing.T) {
	verified := []search.UnifiedSong{
		{Source: "wy", Songmid: "12", Name: "Song", Singer: "Performer"},
		{Source: "wy", Songmid: "12", Name: "Song", Singer: "Performer"}, // 重复
		{Source: "wy", Name: "没有 id 的行"},                                 // 没 id，丢掉
	}
	same := []online.Track{
		// 与核验行同一首（同平台同 id）→ 不该重复出现
		{Platform: "wy", PlatformID: "12", Title: "Song", Artists: []string{"Performer"}},
		{Platform: "mg", PlatformID: "99", Title: "Song", Artists: []string{"Performer"}, Album: "Album", Duration: 240, Quality: "320k"},
	}

	list := mergeLiveCandidates(verified, same)
	if len(list) != 2 {
		t.Fatalf("应有 2 条（1 核验 + 1 同名同版），得到 %d 条：%+v", len(list), list)
	}
	if !list[0].Verified || list[0].Songmid != "12" {
		t.Errorf("第一条应是核验过的原唱版，得到 %+v", list[0])
	}
	if list[1].Verified {
		t.Errorf("第二条是「同名同版」匹配，不该标成已核验：%+v", list[1])
	}
	if list[1].Source != "mg" || list[1].Songmid != "99" || list[1].Singer != "Performer" ||
		list[1].Name != "Song" || list[1].Album != "Album" || list[1].Duration != 240 || list[1].Quality != "320k" {
		t.Errorf("同名同版行的字段没搬全：%+v", list[1])
	}
	if list[1].Note == "" {
		t.Error("同名同版行必须带一句说明，否则用户分不清它没被核验过")
	}
}

func TestMergeLiveCandidatesCapsSameRecordingRows(t *testing.T) {
	same := make([]online.Track, 0, 20)
	for i := 0; i < 20; i++ {
		same = append(same, online.Track{
			Platform:   "mg",
			PlatformID: string(rune('a' + i)),
			Title:      "Song",
			Artists:    []string{"Performer"},
		})
	}

	list := mergeLiveCandidates(nil, same)
	if len(list) != 8 {
		t.Fatalf("同名同版行封顶 8 条，得到 %d 条", len(list))
	}
	for _, c := range list {
		if c.Verified {
			t.Fatalf("没有核验结果时不该出现 Verified=true 的行：%+v", c)
		}
	}
}
