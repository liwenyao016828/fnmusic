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
	"fn-lx-player/pkg/backenddl"
	"fn-lx-player/pkg/config"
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
	// liveResolveBudget 是「取一条可下载直链」的时间上限。
	//
	// 比在线播放宽得多：替换是人工触发的写盘动作，等四十秒换一份完整原版是划算的，
	// 而播放必须几百毫秒内出声。它要盖住「原生解析 + 洛雪逐档问 + 外挂池并发探」
	// 三条渠道的合计耗时（外挂池那一步本身是并发的，等于最慢的单个源）。
	liveResolveBudget = 40 * time.Second
)

var errLiveChanged = errors.New("现场录音已变化，请重新扫描并选择原版")

// liveCandidate 是「选择原版录音」列表里的一行。
//
// 为什么要包一层而不是直接回 search.UnifiedSong：列表里现在有两种来源 ——
// 网易云 credit 核验过的原唱发行版（Verified=true），和按「同名同版」在洛雪 /
// 外挂池里匹配到的录音（Verified=false）。这是**覆盖写本地文件**的操作，
// 用户必须能一眼分开「这是核验过的原唱」和「这是我按名字猜的」，
// 所以核对结论要跟着每一行走，而不是写在列表头上。
type liveCandidate struct {
	search.UnifiedSong
	Verified bool `json:"verified"`
	// Note 是给用户看的一句话（说明这条为什么不是核验过的原唱版）。
	Note string `json:"note,omitempty"`
}

// A revision binds the exact file and the verified releases the user reviewed.
// Only the server's candidate metadata and resolved URL reach the downloader.
type livePreview struct {
	path       string
	file       os.FileInfo
	before     audioprobe.Info
	candidates []liveCandidate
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

// SetSameRecordingSearch 接上「同名同版」候选检索（洛雪 + 外挂池）。
//
// 不接这条线时，候选列表就只有网易云核验过的原唱发行版 —— 老行为。
func (s *Server) SetSameRecordingSearch(search func(ctx context.Context, title, artist string, wantSec int) []online.Track) {
	s.sameRecordingSearch = search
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
	// 两路并行：① 网易云 credit 核验（回答「这是不是原唱发行版」）
	// ② 洛雪 / 外挂池的同名同版匹配（回答「别的渠道有没有这份录音」）。
	//
	// 为什么并行：①是一次搜索，②要问十几个源，串起来用户就要多等一轮。
	// 为什么两样都要：①决定「敢不敢覆盖」的身份，②决定「覆盖时拿不拿得到音频」——
	// 2026-12-01 用户明确要求把后者也列出来（「加候选行」）。
	var (
		verified []search.UnifiedSong
		sameRows []online.Track
		verErr   error
		wg       sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		verified, verErr = findLiveReleases(ctx, track, search.SearchNetEaseCredits)
	}()
	if s.sameRecordingSearch != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sameRows = s.sameRecordingSearch(ctx, track.BaseTitle, track.Artist, int(before.DurationSec))
		}()
	}
	wg.Wait()
	if verErr != nil {
		log.Printf("[LIVE] 查验发行版本失败：%v", verErr)
		errJSON(w, http.StatusBadGateway, "暂时无法查询网易云的原唱版本，请稍后重试")
		return
	}
	list := mergeLiveCandidates(verified, sameRows)
	preview := livePreview{path: track.Path, file: file, before: before, candidates: list}
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		livePathError(w, err)
		return
	}
	var revision string
	if len(list) > 0 {
		var err error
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

// mergeLiveCandidates 把两路结果合成一个列表：核验过的在前，同名同版的在后。
//
// 同名同版的条数**封顶 8 条**：这一路是「问遍十几个源」来的，不封顶时列表会变成
// 十几行长得差不多的东西，反而没人看得下去。核验结果为空时同样封顶 ——
// 那时用户最需要的是「至少能选一条」，不是「把所有源都摆出来」。
func mergeLiveCandidates(verified []search.UnifiedSong, same []online.Track) []liveCandidate {
	const sameCap = 8
	out := make([]liveCandidate, 0, len(verified)+sameCap)
	seen := make(map[string]bool, len(verified)+len(same))
	for _, row := range verified {
		key := strings.ToLower(row.Source) + ":" + row.Songmid
		if row.Songmid == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, liveCandidate{UnifiedSong: row, Verified: true})
	}
	added := 0
	for _, t := range same {
		if added >= sameCap {
			break
		}
		key := strings.ToLower(t.Platform) + ":" + t.PlatformID
		if t.PlatformID == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, liveCandidate{
			UnifiedSong: search.UnifiedSong{
				ID:       t.Platform + "_" + t.PlatformID,
				Songmid:  t.PlatformID,
				Name:     t.Title,
				Singer:   t.Artist(),
				Album:    t.Album,
				Source:   t.Platform,
				Duration: t.Duration,
				Quality:  t.Quality,
			},
			Verified: false,
			Note:     "按同名同版匹配（歌名 + 歌手 + 时长），没有原唱核验",
		})
		added++
	}
	return out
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
	// Source / SourceDetail 说明这份音频实际是从哪条渠道拿的（"dl/mg"、"lx/全豆要"）。
	// 渠道不是候选自己的平台时，Note 里也会点明 —— 换源可以，瞒着用户不行。
	Source       string `json:"source,omitempty"`
	SourceDetail string `json:"source_detail,omitempty"`
	Note         string `json:"note"`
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
	var candidate liveCandidate
	for _, row := range preview.candidates {
		if row.Source == req.Platform && row.Songmid == req.PlatformID {
			candidate = row
			break
		}
	}
	if candidate.Songmid == "" {
		errJSON(w, http.StatusBadRequest, "请选择候选列表里的录音")
		return
	}
	if !candidate.Verified {
		// 同名同版的候选没有原唱核验，用户是知情选择的 —— 留一行日志，
		// 万一覆盖错了能查到当时选的是哪一条。
		log.Printf("[LIVE] 用户选的是「同名同版」候选（未核验原唱）：%s/%s %s - %s",
			candidate.Source, candidate.Songmid, candidate.Name, candidate.Singer)
	}
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		livePathError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Minute)
	defer cancel()
	// 取音不再只问候选自己的平台。
	//
	// 候选的身份是网易云 credit 核验过的原唱录音，这一点不变；变的是「从哪条
	// 渠道拿这份音频」—— 网易云的收费/无版权曲经常一条直链都给不出来，而同一份
	// 录音在洛雪或外挂池里往往拿得到。渠道顺序、同名同版判据、档位排序都由
	// backenddl 的取音计划统一决定（与后台下载、替换音质同一条口径），
	// 这里只负责把它拿到的直链交给落盘那一步。
	resolveCtx, finishResolve := context.WithTimeout(ctx, liveResolveBudget)
	link, err := s.backendCfg.BestLink(resolveCtx, backenddl.Item{
		Name: candidate.Name, Singer: candidate.Singer, Album: candidate.Album,
		Duration: candidate.Duration, Cover: candidate.Cover,
		Platform: candidate.Source, PlatformID: candidate.Songmid,
		// 要最高：这是替换，能拿无损就没有理由拿候选当年声明的那一档。
		Quality: "highest",
	})
	finishResolve()
	if err != nil || strings.TrimSpace(link.URL) == "" {
		log.Printf("[LIVE] 原版取音失败：%s/%s %v", candidate.Source, candidate.Songmid, err)
		errJSON(w, http.StatusBadGateway, "此原版暂时取不到可下载的完整音频，现场录音仍在原处")
		return
	}
	payload := downloader.SongPayload{
		ID: candidate.ID, Name: candidate.Name, Singer: candidate.Singer, Album: candidate.Album,
		Cover: candidate.Cover, Source: candidate.Source, Songmid: candidate.Songmid,
		// Referer 留空让下载器按域名推断：换源之后 CDN 域名已经换了，
		// 拿网易云的 Referer 去打咪咕的链反而是错的。
		URL:      link.URL,
		Duration: candidate.Duration, Interval: candidate.Interval, Quality: link.Tier,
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
	// 汇报「这份录音是从哪条渠道拿的」：换源本身不是问题，瞒着用户才是。
	result.Source = link.Source
	label := liveSourceLabel(link)
	result.SourceDetail = label
	if link.Channel != "" && link.Channel != config.DLChannelNative {
		// 换源这件事本身不是问题，瞒着用户才是 —— 落盘结论里明说这份录音是谁给的。
		result.Note = strings.TrimSpace(result.Note + "；音源来自" + label)
	}
	log.Printf("[LIVE] 原版已取音：%s/%s → %s · %s（%s）", candidate.Source, candidate.Songmid, label, link.Tier, link.Channel)
	s.livePreviews.forget(req.Revision)
	nas.InvalidateScanCacheFile(preview.path)
	nas.InvalidateScanCacheFile(result.Path)
	s.updateLiveIndex(preview.path, result, candidate)
	fnos.ScheduleLibraryRescan()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": result})
}

func (s *Server) updateLiveIndex(oldPath string, result liveReplaceResult, candidate liveCandidate) {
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

// liveSourceLabel 把取音渠道翻成一句人话：「洛雪 · 咪咕」「下载源 · 哔哩」。
//
// 原样把 `lx:mg` / `native/wy` 这种内部短码甩到界面上，用户只会更迷惑；
// 但「换了源」这件事必须让用户看见，所以这里固定给出「渠道 · 音源」两段。
func liveSourceLabel(link backenddl.Link) string {
	name := online.PlatformName(strings.TrimPrefix(link.Source, "lx:"))
	switch link.Channel {
	case config.DLChannelLx:
		return "洛雪 · " + name
	case config.DLChannelMusicDL:
		return "下载源 · " + name
	}
	return name
}
