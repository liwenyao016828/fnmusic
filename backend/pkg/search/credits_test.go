package search

import "testing"

// 守的判据：
//  1. 原唱者只能来自平台曲目信息（网易的 originCoverType / originSongSimpleData）；
//  2. 同 id 空间（wy / lx:wy）按 songmid 对号，最硬 —— 翻唱/原唱都照平台说的标；
//  3. 其它平台只能证明「就是这几位原唱之一」，证明不了就留空（绝不猜翻唱）；
//  4. 同一标题可能对应不同作品，原唱者必须按集合比对；
//  5. 绝不使用本地曲库里的歌手。
func TestEnrichVersionCreditsFillsBySongmid(t *testing.T) {
	useStubClient(t, stubRT{status: 200, body: `{"result":{"songs":[
		{"id":259138,"name":"青花瓷","ar":[{"name":"刘芳"}],"originCoverType":2,"originSongSimpleData":{"artists":[{"name":"周杰伦"}]}},
		{"id":999,"name":"青花瓷","ar":[{"name":"周杰伦"}],"originCoverType":1}
	]}}`})

	songs := []UnifiedSong{
		{Name: "青花瓷", Singer: "刘芳", Source: "wy", Songmid: "259138"},
		{Name: "青花瓷", Singer: "周杰伦", Source: "lx:wy", Songmid: "999"},
		// 酷狗同 id 撞号：不能按 songmid 贴；但平台标过「刘芳 · 青花瓷 = 翻唱」→ 按歌手判翻唱
		{Name: "青花瓷", Singer: "刘芳", Source: "kg", Songmid: "259138"},
		// 平台没有这位歌手唱这个标题的任何条目 → 留空，不猜
		{Name: "青花瓷", Singer: "查无此人", Source: "kg", Songmid: "zzz"},
		{Name: "青花瓷", Singer: "某人", Source: "wy", Songmid: "259138", VersionType: "cover", OriginalArtist: "已有"},
	}

	out := EnrichVersionCredits(songs)
	if out[0].VersionType != "cover" || out[0].OriginalArtist != "周杰伦" {
		t.Errorf("wy 条目应照平台标成 cover/周杰伦，得到 %q/%q", out[0].VersionType, out[0].OriginalArtist)
	}
	if out[1].VersionType != "original" {
		t.Errorf("lx:wy 条目应补成 original，得到 %q", out[1].VersionType)
	}
	if out[2].VersionType != "cover" || out[2].OriginalArtist != "周杰伦" {
		t.Errorf("酷狗刘芳版应判 cover 并带原唱者，得到 %q/%q", out[2].VersionType, out[2].OriginalArtist)
	}
	if out[3].VersionType != "" || out[3].OriginalArtist != "" {
		t.Errorf("平台没这位歌手的条目就留空，得到 %q/%q", out[3].VersionType, out[3].OriginalArtist)
	}
	if out[4].OriginalArtist != "已有" {
		t.Errorf("已有证据不许被覆盖，得到 %q", out[3].OriginalArtist)
	}
	if songs[0].VersionType != "" {
		t.Error("不应修改入参数组")
	}
}

func TestEnrichVersionCreditsCrossPlatformOnlyProvesOriginal(t *testing.T) {
	useStubClient(t, stubRT{status: 200, body: `{"result":{"songs":[
		{"id":1,"name":"夜曲","ar":[{"name":"周杰伦"}],"originCoverType":1},
		{"id":2,"name":"夜曲","ar":[{"name":"许嵩"}],"originCoverType":1}
	]}}`})

	out := EnrichVersionCredits([]UnifiedSong{
		{Name: "夜曲", Singer: "周杰伦", Source: "kg", Songmid: "abc"},
		{Name: "夜曲", Singer: "许嵩", Source: "tx", Songmid: "def"},
		{Name: "夜曲 (Live)", Singer: "周杰伦", Source: "kw", Songmid: "ghi"},
		// 不在原唱者集合里：既不是这几位原唱，也不能证明是翻唱
		{Name: "夜曲", Singer: "庄云霄", Source: "kg", Songmid: "jkl"},
	})
	if out[0].VersionType != "original" || out[0].OriginalArtist != "周杰伦" {
		t.Errorf("同标题同歌手 → original，得到 %q/%q", out[0].VersionType, out[0].OriginalArtist)
	}
	// 同一标题的两位原唱者都要认（「夜曲」周杰伦 / 许嵩 是两首不同的歌）
	if out[1].VersionType != "original" {
		t.Errorf("许嵩版夜曲也是它自己的原唱，应判 original，得到 %q", out[1].VersionType)
	}
	if out[2].VersionType != "original" {
		t.Errorf("「夜曲 (Live)」按主标题归一后应判 original，得到 %q", out[2].VersionType)
	}
	if out[3].VersionType != "" {
		t.Errorf("歌手不在原唱者集合里只能留空，得到 %q", out[3].VersionType)
	}
}

func TestEnrichVersionCreditsLeavesUnknownAlone(t *testing.T) {
	useStubClient(t, stubRT{status: 200, body: `{"result":{"songs":[]}}`})
	out := EnrichVersionCredits([]UnifiedSong{{Name: "查不到的歌", Source: "wy", Songmid: "1"}})
	if out[0].VersionType != "" || out[0].OriginalArtist != "" {
		t.Errorf("查不到就不许编，得到 %q/%q", out[0].VersionType, out[0].OriginalArtist)
	}
	if got := EnrichVersionCredits(nil); got != nil {
		t.Error("空输入应原样返回")
	}
}

func TestCreditLookupTitleStripsVersionTail(t *testing.T) {
	cases := map[string]string{
		"青花瓷":        "青花瓷",
		"青花瓷 (Live)": "青花瓷",
		"青花瓷（正式版）":     "青花瓷",
		"晴天【伴奏】":      "晴天",
	}
	for in, want := range cases {
		if got := creditLookupTitle(in); got != want {
			t.Errorf("creditLookupTitle(%q) = %q, want %q", in, got, want)
		}
	}
}