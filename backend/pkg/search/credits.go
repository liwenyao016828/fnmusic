package search

import "strings"

// 原唱/翻唱证据的补取（2026-11-26）。
//
// 为什么需要这一层：网易云在**搜索**响应里就带了 `originCoverType`
// （1 原唱 / 2 翻唱）与 `originSongSimpleData.artists`（原唱者），
// 这是唯一可信的证据 —— 用户明确要求「不得把曲库里这首歌的歌手当原唱」。
//
// 但搜索并不一定走原生接口：一旦用户把 musicdl 的 `wy` 源打开，
// `SearchContext` 会优先问外挂搜索器（id 空间必须与解析一致，见那里的注释），
// 而外挂返回的条目**没有**这两个字段。结果就是候选列表一条标签都没有 ——
// 比标错更糟：用户看不出谁是谁。
//
// 所以这里按**歌名**回原生搜索一遍，用 songmid 对上号再贴回来。
// 只贴平台明说的，没查到就留空（界面显示「未标注」），绝不按同名或本地歌手猜。

const (
	// 一次候选列表里通常只有一两个歌名（同一个标题的多个版本），
	// 给 6 个足够覆盖「一次搜出好几首歌」的情况，也把上游请求数钉死。
	creditLookupTitles = 6
	creditLookupSize   = 20
)

type versionCredit struct {
	kind     string
	original string
}

// EnrichVersionCredits 给缺少原唱/翻唱证据的候选补上平台声明。
//
// 只处理**同一 id 空间**的条目：网易原生 `wy`，以及走网易 id 的洛雪源 `lx:wy`。
// 其它平台（酷狗 / QQ / 咪咕…）的 songmid 与网易 id 会撞号，拿网易的结果去贴
// 会把「酷狗某首同名翻唱」标成网易的原唱 —— 那正是要避免的误判。
func EnrichVersionCredits(songs []UnifiedSong) []UnifiedSong {
	if len(songs) == 0 {
		return songs
	}

	titles := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	for _, s := range songs {
		if s.VersionType != "" {
			continue
		}
		// 标题收集不看平台：酷狗/QQ 那边的候选也要拿网易的原唱者当尺子，
		// 这正是 credits=1 的意义（外挂与原生都不给版本字段）。
		t := creditLookupTitle(s.Name)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		titles = append(titles, t)
		if len(titles) >= creditLookupTitles {
			break
		}
	}
	if len(titles) == 0 {
		return songs
	}

	credits := make(map[string]versionCredit, len(titles)*4)
	// 按「标题 + 歌手」记平台给过的版本结论，给别的平台当证据用。
	//
	// 为什么按歌手而不是只按标题：同一标题可能是完全不同的作品
	// （「夜曲」周杰伦与许嵩各有一首，两条都是各自的原唱）。
	// 只按标题比会把人家的原唱判成翻唱 —— 实测踩过，用户投诉的正是这类错标。
	//
	// 为什么允许跨平台：酷狗 / QQ / 酷我 / 咪咕的搜索响应里根本没有版本字段，
	// 只有网易有。同一位歌手唱同一首歌，是原唱就是原唱 —— 这与「拿本地曲库
	// 歌手当原唱」是两件事：曲库那首歌本身可能就是别处下的翻唱。
	pairs := make(map[string]map[string]versionCredit, len(titles))
	// 标题 → 平台标明的原唱者集合（来自 oct=1 自己、以及 oct=2 条目里的 osd）。
	//
	// 为什么还要这份集合：版权受限的歌（周杰伦《夜曲》《青花瓷》）在网易
	// 搜索结果里**只有翻唱**，原唱那条根本不出现；但每条翻唱都带着 osd=原唱者。
	// 靠集合就能认出「这位歌手就是原唱」，而且只用于判**原唱**，不会误标翻唱。
	originals := make(map[string]map[string]bool, len(titles))
	for _, t := range titles {
		for _, hit := range searchNetEaseRaw(t, 1, creditLookupSize) {
			if hit.Songmid != "" && hit.VersionType != "" {
				credits[hit.Songmid] = versionCredit{kind: hit.VersionType, original: hit.OriginalArtist}
			}
			if orig := strings.TrimSpace(hit.OriginalArtist); orig != "" {
				if originals[t] == nil {
					originals[t] = make(map[string]bool, 2)
				}
				for _, part := range splitArtists(orig) {
					if n := normalizeArtist(part); n != "" {
						originals[t][n] = true
					}
				}
			}
			if hit.VersionType == "" {
				continue
			}
			for _, part := range splitArtists(hit.Singer) {
				n := normalizeArtist(part)
				if n == "" {
					continue
				}
				if pairs[t] == nil {
					pairs[t] = make(map[string]versionCredit, 4)
				}
				// 先到先得：同一歌手同一标题在平台上可能有多条（原版 / 现场），
				// 「原唱」这条更硬，不要被后到的翻唱条目盖掉。
				if prev, ok := pairs[t][n]; ok && prev.kind == "original" {
					continue
				}
				pairs[t][n] = versionCredit{kind: hit.VersionType, original: hit.OriginalArtist}
			}
		}
	}
	if len(credits) == 0 && len(pairs) == 0 && len(originals) == 0 {
		return songs
	}

	out := make([]UnifiedSong, len(songs))
	copy(out, songs)
	for i := range out {
		if out[i].VersionType != "" {
			continue
		}
		if creditSameIDSpace(out[i].Source) {
			if c, ok := credits[out[i].Songmid]; ok {
				out[i].VersionType = c.kind
				out[i].OriginalArtist = c.original
				continue
			}
		}
		applyCrossPlatform(&out[i], pairs, originals)
	}
	return out
}

// applyCrossPlatform 用平台（网易）对「同标题 + 同一位歌手」的版本结论，去补别的平台的候选。
//
// 只在这两件事同时成立时才写结论：
//   - 平台自己有这个标题下这位歌手的条目，并且标了原唱 / 翻唱；
//   - 标题按主标题归一后完全一致。
// 查不到就留空（界面显示未标注）—— 宁可没有标签，也不能标错。
func applyCrossPlatform(song *UnifiedSong, pairs map[string]map[string]versionCredit, originals map[string]map[string]bool) {
	if song == nil {
		return
	}
	title := creditLookupTitle(song.Name)
	for _, part := range splitArtists(song.Singer) {
		n := normalizeArtist(part)
		if n == "" {
			continue
		}
		// ① 平台对这个「标题 + 歌手」有明确结论（原唱或翻唱）—— 最硬
		if bySinger, ok := pairs[title]; ok {
			if c, hit := bySinger[n]; hit && c.kind != "" {
				song.VersionType = c.kind
				song.OriginalArtist = c.original
				return
			}
		}
		// ② 这位歌手就是平台标明的原唱者 —— 只判原唱，不推翻唱
		if set, ok := originals[title]; ok && set[n] {
			song.VersionType = "original"
			song.OriginalArtist = strings.TrimSpace(part)
			return
		}
	}
}

// splitArtists 拆多歌手字段（"A, B" / "A、B" / "A; B"）。
func splitArtists(joined string) []string {
	return strings.FieldsFunc(joined, func(r rune) bool {
		switch r {
		case ',', '，', '、', '/', '&', ';', '；':
			return true
		}
		return false
	})
}

func normalizeArtist(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r == ' ' || r == '\t' || r == '.' || r == '·' || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
// creditSameIDSpace 判断这一行的 songmid 能不能拿去和网易 id 对照。
func creditSameIDSpace(source string) bool {
	switch source {
	case "wy", "lx:wy":
		return true
	}
	return false
}

// creditLookupTitle 去掉版本尾巴再拿去搜。
//
// 「青花瓷（正式版）」「青花瓷 (Live)」这类标题直接搜会漏掉平台标过原唱的那条，
// 所以按主标题搜；对号仍然只认 songmid 或「同标题 + 歌手是平台标明的原唱者」。
func creditLookupTitle(name string) string {
	t := strings.TrimSpace(name)
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}, {"[", "]"}, {"【", "】"}} {
		if i := strings.Index(t, pair[0]); i > 0 {
			t = strings.TrimSpace(t[:i])
		}
	}
	return t
}