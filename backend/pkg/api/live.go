package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fn-lx-player/pkg/audioprobe"
	"fn-lx-player/pkg/downloader"
	"fn-lx-player/pkg/fnos"
	"fn-lx-player/pkg/library"
	"fn-lx-player/pkg/liveversion"
	"fn-lx-player/pkg/nas"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

const (
	livePreviewTTL   = 15 * time.Minute
	livePreviewLimit = 128
)

var errLiveChanged = errors.New("现场录音已变化，请重新扫描并选择原版")

// A revision binds the exact file and the verified releases the user reviewed.
// Only the server's candidate metadata and resolved URL reach the downloader.
type livePreview struct {
	path       string
	file       os.FileInfo
	before     audioprobe.Info
	candidates []search.UnifiedSong
	expires    time.Time
}

type livePreviewStore struct {
	mu   sync.Mutex
	rows map[string]livePreview
}

func (s *livePreviewStore) issue(preview livePreview) (string, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	revision := hex.EncodeToString(random[:])
	now := time.Now()
	preview.expires = now.Add(livePreviewTTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows == nil {
		s.rows = make(map[string]livePreview)
	}
	var oldest string
	for key, row := range s.rows {
		if !row.expires.After(now) {
			delete(s.rows, key)
			continue
		}
		if oldest == "" || row.expires.Before(s.rows[oldest].expires) {
			oldest = key
		}
	}
	if len(s.rows) >= livePreviewLimit {
		delete(s.rows, oldest)
	}
	s.rows[revision] = preview
	return revision, nil
}

func (s *livePreviewStore) get(revision, path string) (livePreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	preview, ok := s.rows[revision]
	return preview, ok && preview.path == path && preview.expires.After(time.Now())
}

func (s *livePreviewStore) forget(revision string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, revision)
}

func readLiveRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		errJSON(w, http.StatusMethodNotAllowed, "只支持 POST")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.Decode(new(any)) != io.EOF {
		errJSON(w, http.StatusBadRequest, "请求体不是合法的参数对象")
		return false
	}
	return true
}

func livePathError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, nas.ErrPathForbidden), errors.Is(err, nas.ErrNoAllowedRoots):
		status = http.StatusForbidden
	case errors.Is(err, nas.ErrPathNotFound), os.IsNotExist(err):
		status = http.StatusNotFound
	case errors.Is(err, errLiveChanged):
		status = http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	}
	errJSON(w, status, err.Error())
}

func (s *Server) handleLiveScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dir string `json:"dir"`
	}
	if !readLiveRequest(w, r, &req) {
		return
	}
	dir := s.libraryDirOrDefault(req.Dir)
	if dir == "" {
		livePathError(w, nas.ErrNoAllowedRoots)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	data, err := liveversion.Scan(ctx, dir)
	// A timed-out scan can still show the usable portion with its truncation flag.
	if err != nil && !(errors.Is(err, context.DeadlineExceeded) && data.Dir != "") {
		livePathError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": data})
}

func (s *Server) handleLiveCandidates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !readLiveRequest(w, r, &req) {
		return
	}
	track, file, err := liveversion.Inspect(req.Path)
	if err != nil {
		livePathError(w, err)
		return
	}
	if !liveSourcePath(track.Path, req.Path) {
		errJSON(w, http.StatusBadRequest, "请选择扫描列表中的现场文件")
		return
	}
	before, _ := audioprobe.Probe(track.Path)
	before.Size = file.Size()
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	list, err := findLiveReleases(ctx, track, search.SearchNetEaseCredits)
	if err != nil {
		log.Printf("[LIVE] 查验发行版本失败：%v", err)
		errJSON(w, http.StatusBadGateway, "暂时无法查询网易云的原唱版本，请稍后重试")
		return
	}
	preview := livePreview{path: track.Path, file: file, before: before, candidates: list}
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		livePathError(w, err)
		return
	}
	var revision string
	if len(list) > 0 {
		revision, err = s.livePreviews.issue(preview)
		if err != nil {
			errJSON(w, http.StatusInternalServerError, "无法生成候选凭据，请重试")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": map[string]any{
		"revision": revision, "list": list, "before": before,
	}})
}

func findLiveReleases(ctx context.Context, track liveversion.Track, lookup func(context.Context, string) ([]search.UnifiedSong, error)) ([]search.UnifiedSong, error) {
	if track.Artist == "" || track.BaseTitle == "" {
		return []search.UnifiedSong{}, nil
	}
	rows, err := lookup(ctx, track.BaseTitle+" "+track.Artist)
	if err != nil {
		return nil, err
	}
	list := liveversion.OriginalCandidates(track, rows, rows)
	if len(list) > 0 {
		return list, nil
	}
	// A title-only search can return the original singer of a known Live cover.
	more, err := lookup(ctx, track.BaseTitle)
	if err != nil {
		return nil, err
	}
	rows = append(rows, more...)
	if list := liveversion.OriginalCandidates(track, rows, rows); len(list) > 0 {
		return list, nil
	}
	return []search.UnifiedSong{}, nil
}

func liveSourcePath(canonical, raw string) bool {
	if canonical != filepath.Clean(strings.TrimSpace(raw)) {
		return false
	}
	for _, part := range strings.Split(canonical, string(filepath.Separator)) {
		if part == ".tidy_trash" || strings.HasPrefix(part, ".live-replace-") {
			return false
		}
	}
	return true
}

type liveReplaceResult struct {
	OK         bool            `json:"ok"`
	Path       string          `json:"path"`
	BackupPath string          `json:"backup_path"`
	Before     audioprobe.Info `json:"before"`
	After      audioprobe.Info `json:"after"`
	Tier       string          `json:"tier,omitempty"`
	Note       string          `json:"note"`
}

func (s *Server) handleLiveReplace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path       string `json:"path"`
		Revision   string `json:"revision"`
		Platform   string `json:"platform"`
		PlatformID string `json:"platform_id"`
	}
	if !readLiveRequest(w, r, &req) {
		return
	}
	if s.downloader == nil || s.backendCfg.Pool == nil {
		errJSON(w, http.StatusServiceUnavailable, "原版录音下载暂不可用")
		return
	}
	preview, ok := s.livePreviews.get(req.Revision, req.Path)
	if !ok {
		errJSON(w, http.StatusConflict, "候选已失效，请重新查找原版录音")
		return
	}
	var candidate search.UnifiedSong
	for _, row := range preview.candidates {
		if row.Source == req.Platform && row.Songmid == req.PlatformID {
			candidate = row
			break
		}
	}
	if candidate.Songmid == "" {
		errJSON(w, http.StatusBadRequest, "请选择已核验的原版录音")
		return
	}
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		livePathError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Minute)
	defer cancel()
	resolveCtx, finishResolve := context.WithTimeout(ctx, 25*time.Second)
	resolved, err := s.backendCfg.Pool.ResolveLadder(resolveCtx, candidate.Source, candidate.Songmid, nil)
	finishResolve()
	if err != nil || resolved == nil || resolved.URL == "" {
		errJSON(w, http.StatusBadGateway, "此原版暂时取不到可下载的完整音频，现场录音仍在原处")
		return
	}
	payload := downloader.SongPayload{
		ID: candidate.ID, Name: candidate.Name, Singer: candidate.Singer, Album: candidate.Album,
		Cover: candidate.Cover, Source: candidate.Source, Songmid: candidate.Songmid,
		URL: resolved.URL, Referer: online.MediaHeaders(resolved.Headers)["referer"],
		Duration: candidate.Duration, Interval: candidate.Interval, Quality: resolved.Tier,
		Year: candidate.Year, Track: candidate.Track, Disc: candidate.Disc,
	}
	result, err := replaceLiveFile(ctx, preview, payload, s.downloader.DownloadStaged)
	if err != nil {
		status := http.StatusBadGateway
		switch {
		case errors.Is(err, errLiveChanged), errors.Is(err, errLiveCollision), errors.Is(err, errLiveBusy):
			status = http.StatusConflict
		case errors.Is(err, nas.ErrPathForbidden), errors.Is(err, nas.ErrNoAllowedRoots):
			status = http.StatusForbidden
		case errors.Is(err, context.DeadlineExceeded):
			status = http.StatusGatewayTimeout
		}
		errJSON(w, status, err.Error())
		return
	}
	s.livePreviews.forget(req.Revision)
	nas.InvalidateScanCacheFile(preview.path)
	nas.InvalidateScanCacheFile(result.Path)
	s.updateLiveIndex(preview.path, result, candidate)
	fnos.ScheduleLibraryRescan()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": result})
}

func (s *Server) updateLiveIndex(oldPath string, result liveReplaceResult, candidate search.UnifiedSong) {
	index := s.libraryIndex()
	if index == nil {
		return
	}
	fi, err := os.Stat(result.Path)
	if err != nil {
		return
	}
	index.Remove(oldPath)
	index.Upsert(library.Entry{
		Path: result.Path, MTime: fi.ModTime().Unix(), Size: fi.Size(), Format: result.After.Container,
		Title: candidate.Name, Artist: candidate.Singer, Album: candidate.Album,
	})
	if err := index.Save(); err != nil {
		log.Printf("[LIVE] 原版已安装，保存曲库索引失败：%v", err)
	}
}
