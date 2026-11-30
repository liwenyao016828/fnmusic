// Package liveversion detects local concert recordings and filters original studio releases.
package liveversion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"fn-lx-player/pkg/audioext"
	"fn-lx-player/pkg/dirwalk"
	"fn-lx-player/pkg/namefmt"
	"fn-lx-player/pkg/nas"
	"fn-lx-player/pkg/tags"
)

const (
	maxScanEntries = 20_000
	maxLiveTracks  = 500
	scanBatchSize  = 128
	maxTagText     = 1024 // Bound the text retained per tag field in a report.
)

var (
	ErrNotDirectory   = errors.New("扫描目标不是目录")
	ErrNotRegular     = errors.New("目标不是非空普通音频文件")
	ErrNoLiveMarker   = errors.New("没有明确的现场版本标记")
	ErrUnreadableMeta = errors.New("无法读取音频元数据")
	errPathChanged    = errors.New("扫描期间路径或文件已变化")
)

// Track describes a detected local performance.
type Track struct {
	Path      string `json:"path"`
	Title     string `json:"title"`
	Artist    string `json:"artist"`
	Album     string `json:"album,omitempty"`
	BaseTitle string `json:"base_title"`
	Detail    string `json:"detail"`
	Size      int64  `json:"size,omitempty"`
}

// ScanResult reports the examined audio files and any gaps in the scan.
type ScanResult struct {
	Dir               string  `json:"dir"`
	Scanned           int     `json:"scanned"`
	Tracks            []Track `json:"tracks"`
	Truncated         bool    `json:"truncated"`
	SkippedUnreadable int     `json:"skipped_unreadable,omitempty"` // Files or directories.
}

// Scan examines one authorized directory. It skips symlinks, hidden entries,
// and the library's standard excluded directories. Child access errors are
// counted in the result. A root access error or cancellation is also returned.
func Scan(ctx context.Context, dir string) (ScanResult, error) {
	result := ScanResult{Tracks: []Track{}}
	if err := ctx.Err(); err != nil {
		result.Truncated = true
		return result, err
	}
	root, err := nas.ResolveSafePath(dir)
	if err != nil {
		return result, err
	}
	if root != filepath.Clean(strings.TrimSpace(dir)) {
		return result, fmt.Errorf("%w: %s", errPathChanged, dir)
	}
	result.Dir = filepath.ToSlash(root)
	entries := 0
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := openDirectory(path)
		if err != nil {
			return err
		}
		defer f.Close()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			// ReadDir in batches so even a single very wide directory is bounded.
			batch, readErr := f.ReadDir(scanBatchSize)
			for _, entry := range batch {
				if err := ctx.Err(); err != nil {
					return err
				}
				if entries == maxScanEntries || len(result.Tracks) == maxLiveTracks {
					result.Truncated = true
					return nil
				}
				entries++
				name := entry.Name()
				if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				child := filepath.Join(path, name)
				if entry.IsDir() {
					if slices.Contains(dirwalk.DefaultExcludeDirs, name) {
						continue
					}
					if depth == dirwalk.DefaultMaxDepth {
						result.Truncated = true
						continue
					}
					if err := walk(child, depth+1); err != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						result.SkippedUnreadable++
					}
					continue
				}
				if !entry.Type().IsRegular() || !audioext.Has(child) {
					continue
				}
				result.Scanned++
				track, _, err := inspect(child, true)
				switch {
				case err == nil:
					result.Tracks = append(result.Tracks, track)
				case !errors.Is(err, ErrNoLiveMarker):
					result.SkippedUnreadable++
				}
			}
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	err = walk(root, 0)
	if err == nil {
		err = ctx.Err()
	}
	result.Truncated = result.Truncated || err != nil || result.SkippedUnreadable > 0
	sort.Slice(result.Tracks, func(i, j int) bool { return result.Tracks[i].Path < result.Tracks[j].Path })
	return result, err
}

// openDirectory insists that each directory still resolves to the enumerated
// path. A swapped directory symlink can otherwise lead to another allowed root.
func openDirectory(path string) (*os.File, error) {
	real, err := nas.ResolveSafePath(path)
	if err != nil {
		return nil, err
	}
	if real != path {
		return nil, errPathChanged
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, ErrNotDirectory
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, errPathChanged
	}
	real, err = nas.ResolveSafePath(path)
	if err != nil || real != path {
		f.Close()
		return nil, errPathChanged
	}
	return f, nil
}

// Inspect checks one regular audio file in the authorized roots, returning its
// canonical path and filesystem identity for the caller to recheck before use.
func Inspect(path string) (Track, os.FileInfo, error) {
	return inspect(path, false)
}

func inspect(path string, requireCanonical bool) (Track, os.FileInfo, error) {
	real, err := nas.ResolveSafePath(path)
	if err != nil {
		return Track{}, nil, err
	}
	if requireCanonical && real != path {
		return Track{}, nil, errPathChanged
	}
	if !audioext.Has(real) {
		return Track{}, nil, nas.ErrPathNotAudio
	}
	info, err := os.Lstat(real)
	if err != nil {
		return Track{}, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return Track{}, nil, ErrNotRegular
	}
	meta, err := tags.Read(real)
	if err != nil && !errors.Is(err, tags.ErrUnsupportedFormat) {
		return Track{}, nil, fmt.Errorf("%w: %w", ErrUnreadableMeta, err)
	}
	afterPath, err := nas.ResolveSafePath(real)
	if err != nil || afterPath != real {
		return Track{}, nil, errPathChanged
	}
	after, err := os.Lstat(real)
	if err != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return Track{}, nil, errPathChanged
	}

	stem := strings.TrimSuffix(filepath.Base(real), filepath.Ext(real))
	fallbackArtist, fallbackTitle := namefmt.Parse(stem)
	// An untagged "Song - Live" can be a bare title. Do not mistake the
	// title for a performer when the rest of the name is only a Live label.
	if isLiveLabel(fallbackTitle) {
		if _, marker := splitLiveTitle(stem); marker != "" {
			fallbackArtist, fallbackTitle = "", stem
		}
	}
	tagTitle, artist, album := cleanText(meta.Title), cleanText(meta.Artist), cleanText(meta.Album)
	filenameTitle := cleanText(fallbackTitle)
	filenameBase, filenameMarker := splitLiveTitle(filenameTitle)
	title := tagTitle
	if title == "" {
		title = filenameTitle
	}
	base, marker := splitLiveTitle(title)
	if artist == "" && sameSongTitle(base, filenameBase) {
		artist = cleanText(fallbackArtist)
	}
	var detail string
	switch {
	case marker != "" && tagTitle != "":
		detail = "标题：" + marker
	case marker != "":
		detail = "文件名：" + marker
	default:
		if marker = albumLiveMarker(album); marker != "" {
			detail = "专辑：" + marker
		} else if filenameMarker != "" && sameSongTitle(base, filenameBase) {
			detail = "文件名：" + filenameMarker
		}
	}
	if base == "" || detail == "" {
		return Track{}, nil, ErrNoLiveMarker
	}
	return Track{
		Path: filepath.ToSlash(real), Title: title, Artist: artist, Album: album,
		BaseTitle: base, Detail: detail, Size: after.Size(),
	}, after, nil
}

func cleanText(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "\x00"))
	if len(s) > maxTagText || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\ufffd") {
		return ""
	}
	return s
}

var englishLiveLabel = regexp.MustCompile(`(?i)^(?:live|unplugged|in concert)(?:[\pZ\s]*(?:版|版本|实录|實錄)|[\pZ\s]+(?:version|recording|acoustic|sessions?|concert|[12][0-9]{3}|(?:at|from|in|on)[\pZ\s]+.+))?$`)
var chineseLiveLabel = regexp.MustCompile(`^(?:现[场場]|現[场場]|演唱[会會]|音[乐樂][会會]|不插[电電]|巡[回迴]演唱[会會])(?:\s*live|版|版本|实录|實錄|现场|現場|现场版|現場版|录音|錄音)?$`)
var concertRecordingSuffix = regexp.MustCompile(`(?:演唱[会會]|音[乐樂][会會])(?:现场|現場|版|现场版|現場版|实录|實錄)$`)
var datedConcertLabel = regexp.MustCompile(`^[12][0-9]{3}.*(?:演唱[会會]|音[乐樂][会會])$`)

// splitLiveTitle strips only recognized trailing annotations. Parentheses that
// describe the work itself, e.g. "Song (Part II)", are retained verbatim.
func splitLiveTitle(title string) (base, marker string) {
	base = strings.TrimSpace(title)
	for {
		next, label := trailingLiveLabel(base)
		if next == "" || label == "" {
			return base, marker
		}
		if marker == "" {
			marker = label
		}
		base = next
	}
}

func trailingLiveLabel(title string) (base, label string) {
	if title == "" {
		return "", ""
	}
	// Strip only the final bracket group, and only when the entire group is a
	// recognized concert label. A marker inside an ordinary subtitle is ignored.
	closing, _ := utf8.DecodeLastRuneInString(title)
	const left, right = "(（[【［", ")）]】］"
	for i, r := range []rune(right) {
		if closing != r {
			continue
		}
		start := strings.LastIndex(title, string([]rune(left)[i]))
		if start > 0 {
			inner := strings.TrimSpace(title[start+utf8.RuneLen([]rune(left)[i]) : len(title)-utf8.RuneLen(closing)])
			if !strings.ContainsAny(inner, left+right) && isLiveLabel(inner) {
				return trimVersionSeparator(title[:start]), inner
			}
		}
		return "", ""
	}

	for i, r := range title {
		if i > 0 && (unicode.IsSpace(r) || strings.ContainsRune("-–—_·", r)) {
			part := strings.TrimSpace(title[i+utf8.RuneLen(r):])
			if isLiveLabel(part) {
				return trimVersionSeparator(title[:i]), part
			}
		}
	}
	// Common compact suffixes such as 晴天Live and 晴天現場版. Bare Chinese
	// nouns need a delimiter: 生活现场 and like titles are otherwise ambiguous.
	for _, suffix := range []string{"live", "live版", "现场版", "現場版", "演唱会版", "演唱會版"} {
		i := len(title) - len(suffix)
		if i <= 0 || !strings.EqualFold(title[i:], suffix) {
			continue
		}
		previous, _ := utf8.DecodeLastRuneInString(title[:i])
		if unicode.Is(unicode.Han, previous) {
			return title[:i], title[i:]
		}
	}
	return "", ""
}

func trimVersionSeparator(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("-–—_·", r)
	})
}

func isLiveLabel(s string) bool {
	return englishLiveLabel.MatchString(s) || chineseLiveLabel.MatchString(s) ||
		concertRecordingSuffix.MatchString(s) || datedConcertLabel.MatchString(s)
}

var albumConcert = regexp.MustCompile(`演唱[会會]|音[乐樂][会會]|(?:现场|現場)(?:版|录音|錄音|实录|實錄|专辑|專輯)|不插[电電]`)
var albumEnglishConcert = regexp.MustCompile(`(?i)\b(?:live[\pZ\s]+(?:at|in|on|from|session[s]?|recording[s]?|concert|album)\b|in concert\b|unplugged\b)`)

func albumLiveMarker(album string) string {
	if _, marker := splitLiveTitle(album); marker != "" {
		return marker
	}
	if isLiveLabel(album) {
		return album
	}
	if marker := albumConcert.FindString(album); marker != "" {
		return marker
	}
	return albumEnglishConcert.FindString(album)
}
