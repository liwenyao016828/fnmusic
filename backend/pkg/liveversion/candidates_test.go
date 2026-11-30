package liveversion

import (
	"reflect"
	"testing"

	"fn-lx-player/pkg/search"
)

func native(id, title, singer string) search.UnifiedSong {
	return search.UnifiedSong{ID: "wy_" + id, Songmid: id, Source: "wy", RawSource: "wy", Name: title, Singer: singer, Duration: 240}
}

func TestOriginalCandidatesRequireExactTitleAndFullProviderCredit(t *testing.T) {
	track := Track{Title: "夜曲 (Live)", BaseTitle: "夜曲", Artist: "周杰伦"}
	songs := []search.UnifiedSong{
		native("1", "夜曲", "周杰伦"),
		native("2", "夜曲", "许嵩"),
		native("3", "夜曲 (电影主题曲)", "周杰伦"),
		native("4", "夜曲 (Live)", "周杰伦"),
		native("5", "夜曲", "周杰伦"),
		native("6", "夜曲", "周杰伦"),
		native("7", "夜曲", "周杰伦"),
		native("8", "夜曲", "周杰伦"),
		native("9", "夜曲", "周杰伦"),
		native("10", "夜曲 - Acoustic", "周杰伦"),
		native("11", "夜曲", "周杰伦, 嘉宾"),
	}
	songs[4].Album = "演唱会精选"
	songs[5].Album = "Remastered Collection"
	songs[6].Duration = 30
	songs[7].VersionType = "cover"
	credits := append([]search.UnifiedSong(nil), songs...)
	for i := range credits {
		if credits[i].VersionType == "" {
			credits[i].VersionType = "original"
		}
	}
	credits[8].VersionType = "" // Same title and singer, but no positive credit.
	got := OriginalCandidates(track, songs, credits)
	if len(got) != 1 || got[0].Songmid != "1" {
		t.Fatalf("got %+v; want only exact-title native original id 1", got)
	}
	if len(OriginalCandidates(track, songs, nil)) != 0 {
		t.Fatal("local singer/title must not establish original identity without provider evidence")
	}
	forged := []search.UnifiedSong{{Source: "kg", Songmid: "1", Name: "夜曲", Singer: "周杰伦", VersionType: "original"}}
	if len(OriginalCandidates(track, songs, forged)) != 0 {
		t.Fatal("non-native credit must not be trusted")
	}
}

func TestUnlabelledAlternateCannotBorrowAnotherRecordingCredit(t *testing.T) {
	track := Track{BaseTitle: "夜曲", Artist: "A"}
	anchor := native("1", "夜曲", "A")
	anchor.VersionType = "original"
	alternate := native("2", "夜曲", "A")
	alternate.Album = "Another recording"
	if got := OriginalCandidates(track, []search.UnifiedSong{anchor, alternate}, []search.UnifiedSong{anchor}); len(got) != 1 || got[0].Songmid != "1" {
		t.Fatalf("unlabelled alternate borrowed an independent credit: %+v", got)
	}
	crossPlatform := anchor
	crossPlatform.Source, crossPlatform.RawSource, crossPlatform.ID = "tx", "tx", "same-number"
	if got := OriginalCandidates(track, []search.UnifiedSong{crossPlatform}, []search.UnifiedSong{anchor}); len(got) != 0 {
		t.Fatal("matching album/duration cannot authorize a different platform ID")
	}
	conflict := anchor
	conflict.Duration++
	if got := OriginalCandidates(track, []search.UnifiedSong{conflict}, []search.UnifiedSong{anchor}); len(got) != 0 {
		t.Fatal("conflicting same-ID metadata was accepted")
	}
}

func TestOriginalCandidatesUseExactLiveCoverCredit(t *testing.T) {
	track := Track{BaseTitle: "青花瓷", Title: "青花瓷 (Live)", Artist: "翻唱歌手"}
	studio := native("10", "青花瓷", "周杰伦")
	studio.VersionType = "original"
	live := native("11", "青花瓷 (Live)", "翻唱歌手")
	live.VersionType, live.OriginalArtist = "cover", "周杰伦"
	wrongWork := native("12", "青花瓷 (Live)", "其他歌手")
	wrongWork.VersionType, wrongWork.OriginalArtist = "cover", "其他原唱"
	localStudio := native("13", "青花瓷", track.Artist)
	localStudio.VersionType = "original"
	songs := []search.UnifiedSong{studio, live, wrongWork, localStudio}
	if got := OriginalCandidates(track, songs, songs); len(got) != 1 || got[0].Songmid != "10" {
		t.Fatalf("got %+v; want only the studio release linked by the exact Live cover", got)
	}
	if got := OriginalCandidates(track, songs, []search.UnifiedSong{live}); len(got) != 0 {
		t.Fatal("a Live cover credit alone cannot identify which studio recording is original")
	}
	conflict := live
	conflict.ID, conflict.Songmid, conflict.OriginalArtist = "wy_14", "14", "其他原唱"
	if got := OriginalCandidates(track, songs, append(songs, conflict)); len(got) != 0 {
		t.Fatal("conflicting Live cover credits must produce no result")
	}
	live.Name = "青花瓷 (Remix)"
	if len(OriginalCandidates(track, songs, []search.UnifiedSong{studio, live})) != 0 {
		t.Fatal("a remix credit is not a Live cover credit")
	}
	live.Name, live.OriginalArtist = "青花瓷 (Live)", ""
	if len(OriginalCandidates(track, songs, []search.UnifiedSong{studio, live, localStudio})) != 0 {
		t.Fatal("missing original credit must not fall back to the cover performer")
	}
}

func TestArtistIdentityIsNotSubstringOrPrimaryOnly(t *testing.T) {
	for _, pair := range [][2]string{{"A", "AB"}, {"A", "A, B"}, {"A & B", "B, A"}, {"", "A"}} {
		if artistCreditKey(pair[0]) == artistCreditKey(pair[1]) {
			t.Errorf("unexpected artist match %q / %q", pair[0], pair[1])
		}
	}
	if artistCreditKey("A / B") != artistCreditKey("A、B") {
		t.Fatal("equivalent full credited lists should match")
	}
}

func TestOrdinaryTitlesAreNotLive(t *testing.T) {
	for _, title := range []string{"Alive", "Delivery", "Liverpool", "生活现场", "现场直播指南", "Love - Live Your Life", "夜曲 (Live Your Life)", "夜曲 (Alive Remix)"} {
		if base, marker := splitLiveTitle(title); marker != "" || base != title {
			t.Errorf("ordinary title %q became %q (%q)", title, base, marker)
		}
	}
	for _, title := range []string{"晴天 Live", "晴天（現場版）", "晴天 [演唱會]", "夜曲-不插電", "夜曲 (Unplugged)", "夜曲Live", "夜曲 (Live at Wembley)", "夜曲 (2007世界巡回演唱会)"} {
		if _, marker := splitLiveTitle(title); marker == "" {
			t.Errorf("missed concert marker: %q", title)
		}
	}
}

func TestBaseTitlePreservesNonVersionBrackets(t *testing.T) {
	cases := map[string]string{
		"夜曲 (Live)": "夜曲", "夜曲（現場版）": "夜曲", "夜曲 [Live] (Unplugged)": "夜曲",
		"夜曲 - Live": "夜曲", "夜曲 (电影主题曲)": "夜曲 (电影主题曲)",
		"夜曲 (电影主题曲) (Live)": "夜曲 (电影主题曲)", "Alive": "Alive",
		"夜曲 (Part II)": "夜曲 (Part II)", "夜曲 (feat. A)": "夜曲 (feat. A)",
	}
	for input, want := range cases {
		base, _ := splitLiveTitle(input)
		if base != want {
			t.Errorf("splitLiveTitle(%q) = %q, want %q", input, base, want)
		}
	}
}

func TestCandidateFilterDoesNotMutateInputs(t *testing.T) {
	song := native("1", "Song", "A")
	credit := song
	credit.VersionType = "original"
	songs, credits := []search.UnifiedSong{song}, []search.UnifiedSong{credit}
	beforeSongs, beforeCredits := append([]search.UnifiedSong(nil), songs...), append([]search.UnifiedSong(nil), credits...)
	_ = OriginalCandidates(Track{BaseTitle: "Song", Artist: "A"}, songs, credits)
	if !reflect.DeepEqual(songs, beforeSongs) || !reflect.DeepEqual(credits, beforeCredits) {
		t.Fatal("candidate filtering mutated caller-owned slices")
	}
}
