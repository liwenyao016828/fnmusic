package intercept

import (
	"strings"
	"unicode/utf8"
)

// trackLabel 把一首歌压成日志里认得出的一行：《歌名》- 歌手。
//
// 日志是给人在「操作日志」里翻的：`f38ba26866b68cca6b43c9dc4a0b92a1`、
// `kg/74A85210E384025F683D2DE31C4BAF38` 这种主键对不上任何一首歌，
// 出问题时只能再点一次播放去猜是哪首。只用于日志 —— 界面文案有各自的拼法
// （`describeSource` / `liveSourceLabel` 等），别拿这个去拼给用户看。
func trackLabel(title, artist string) string {
	title = strings.TrimSpace(title)
	artist = strings.TrimSpace(artist)
	switch {
	case title == "" && artist == "":
		return "未知曲目"
	case title == "":
		return "《未知曲目》- " + artist
	case artist == "":
		return "《" + title + "》"
	default:
		return "《" + title + "》- " + artist
	}
}

// shortID 日志里的短主键：guid（32 位）、songmid 哈希这类太长的截到前 8 位。
//
// 留着是为了能跟别的行（`/api/now?guid=`、宿主日志）对上号，截断是为了
// 别让一行日志只剩主键。8 位以内原样返回，不会把短 id 截坏。
func shortID(id string) string {
	id = strings.TrimSpace(id)
	if utf8.RuneCountInString(id) <= 8 {
		return id
	}
	r := []rune(id)
	return string(r[:8]) + "…"
}
