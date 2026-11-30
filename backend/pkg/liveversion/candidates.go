package liveversion

import (
	"regexp"
	"strings"

	"fn-lx-player/pkg/match"
	"fn-lx-player/pkg/search"
)

// OriginalCandidates returns songs supported by an explicit original credit on
// the same native NetEase recording. The performer must match the local credit
// or the original performer explicitly named by a matching native Live cover.
// nativeCredits must contain raw provider results, before search enrichment.
func OriginalCandidates(track Track, songs, nativeCredits []search.UnifiedSong) []search.UnifiedSong {
	wantTitle := strings.TrimSpace(track.BaseTitle)
	if wantTitle == "" {
		wantTitle, _ = splitLiveTitle(track.Title)
	}
	wantArtist := artistCreditKey(track.Artist)
	if wantTitle == "" || wantArtist == "" || len(songs) == 0 {
		return nil
	}

	// When the native catalog identifies this local performance as a cover,
	// use its original credit instead. Conflicting or missing original credits
	// for a matching Live cover leave the work's identity unresolved.
	var coverArtist string
	for _, credit := range nativeCredits {
		if nativeSongID(credit) == "" || versionType(credit) != "cover" || artistCreditKey(credit.Singer) != wantArtist {
			continue
		}
		title, live := splitLiveTitle(credit.Name)
		if !sameSongTitle(title, wantTitle) || (live == "" && albumLiveMarker(credit.Album) == "") {
			continue
		}
		if match.IsPreview(catalog(credit)) {
			continue
		}
		original := artistCreditKey(credit.OriginalArtist)
		if original == "" || (coverArtist != "" && coverArtist != original) {
			return nil
		}
		coverArtist = original
	}
	if coverArtist != "" {
		wantArtist = coverArtist
	}

	originals := make(map[string]search.UnifiedSong)
	blocked := make(map[string]bool)
	for _, credit := range nativeCredits {
		id := nativeSongID(credit)
		if id == "" {
			continue
		}
		if versionType(credit) != "original" || !sameSongTitle(credit.Name, wantTitle) ||
			artistCreditKey(credit.Singer) != wantArtist || !studioRelease(credit) {
			blocked[id] = true
			continue
		}
		if credited := strings.TrimSpace(credit.OriginalArtist); credited != "" && artistCreditKey(credited) != wantArtist {
			blocked[id] = true
			continue
		}
		originals[id] = credit
	}

	var result []search.UnifiedSong
	for _, song := range songs {
		id := nativeSongID(song)
		credit, credited := originals[id]
		if !credited || blocked[id] || !sameSongTitle(song.Name, wantTitle) ||
			artistCreditKey(song.Singer) != wantArtist || !studioRelease(song) {
			continue
		}
		// Conflicting album/duration metadata for the same ID is not evidence of
		// a studio recording. The exact raw ID is required even when these agree.
		if song.Album != "" && credit.Album != "" && !sameSongTitle(song.Album, credit.Album) {
			continue
		}
		if catalog(song).Duration != catalog(credit).Duration {
			continue
		}
		result = append(result, song)
		delete(originals, id)
	}
	return result
}

func sameSongTitle(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func versionType(s search.UnifiedSong) string {
	return strings.ToLower(strings.TrimSpace(s.VersionType))
}

func nativeSongID(s search.UnifiedSong) string {
	if s.Source != "wy" || (s.RawSource != "" && s.RawSource != "wy") {
		return ""
	}
	id := strings.TrimSpace(s.Songmid)
	if byID, ok := strings.CutPrefix(strings.TrimSpace(s.ID), "wy_"); ok {
		if id != "" && byID != id {
			return ""
		}
		id = byID
	}
	if id == "" || id[0] < '1' || id[0] > '9' || strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return ""
	}
	return id
}

func catalog(s search.UnifiedSong) match.Catalog {
	duration := s.Duration
	if duration <= 0 || (s.Interval > 0 && s.Interval < duration) {
		duration = s.Interval
	}
	return match.Catalog{Name: s.Name, Album: s.Album, Duration: duration}
}

var alternateTitleSuffix = regexp.MustCompile(`(?i)(?:^|[\pZ\s_\-–—])(?:acoustic|demo|remix|cover|instrumental|karaoke|remaster(?:ed)?|radio edit|extended|sped up|slowed)(?:[\pZ\s]+(?:version|mix|[12][0-9]{3}))?$`)
var otherReleaseMarker = regexp.MustCompile(`(?i)試聴|节选|節選|高潮版|副歌版|精华版|精華版|剪辑版|剪輯版|翻唱版|重新录制|重新錄製|重录版|重錄版|\b(?:excerpt|short version|re-record(?:ed|ing)?)\b`)

func studioRelease(s search.UnifiedSong) bool {
	if kind := versionType(s); kind != "" && kind != "original" {
		return false
	}
	c := catalog(s)
	if c.Duration <= 0 || match.IsPreview(c) || match.BracketedVariant(s.Name) ||
		match.IsVariant(match.Catalog{Album: s.Album}) || albumLiveMarker(s.Album) != "" {
		return false
	}
	_, live := splitLiveTitle(s.Name)
	return live == "" && !alternateTitleSuffix.MatchString(s.Name) &&
		!otherReleaseMarker.MatchString(s.Name) && !otherReleaseMarker.MatchString(s.Album)
}

var artistSeparators = strings.NewReplacer("，", ",", "、", ",", "；", ",", ";", ",", " / ", ",", " & ", ",")

// Preserve the full list in order, with punctuation within names intact.
func artistCreditKey(s string) string {
	parts := strings.Split(artistSeparators.Replace(s), ",")
	for i, p := range parts {
		parts[i] = strings.ToLower(strings.Join(strings.Fields(p), " "))
		if parts[i] == "" {
			return ""
		}
	}
	return strings.Join(parts, ",")
}
