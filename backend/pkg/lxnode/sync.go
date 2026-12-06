package lxnode

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScriptEntry 是一个「要落到宿主目录里」的音源。
//
// # 为什么必须带 ID
//
// 以前这里只有「脚本名 → 正文」一个 map，键是**名字**。而名字是用户可编辑的，
// 两个不同来源完全可能同名 —— 真机 2026-12-02 就撞上了：配置里两份都叫
// 「全豆要[聚合音源]」，map 后一份直接覆盖前一份，于是**配置 6 个源、宿主里只有
// 5 个脚本**，重启（也就是每次应用更新）后少一个，用户看到的就是
// 「我导入的音源，更新后就消失了」。
//
// 名字可以撞，ID（内容哈希）不会。所以文件名由「名字 + 冲突时的 ID 尾部」决定，
// 而落盘与取链白名单都走 AssignScriptFiles 这一处。
type ScriptEntry struct {
	ID   string
	Name string
	Body string
}

// ScriptFile 是「一个源最终落成哪个文件」的结论。
type ScriptFile struct {
	ID   string
	File string
	Body string
}

// AssignScriptFiles 给一批源分配落盘文件名，同名的自动错开。
//
// 规则：第一个用干净的 `名字.js`（老用户的路径不变），后面撞名的追加
// `_<id 尾 6 位>`。顺序由调用方给（= 用户的启用池顺序），同一份输入反复算出来的
// 结果一定一样 —— 落盘那一步和取链白名单必须拿到同一批文件名，否则就是
// 「界面测速全绿、下载却一律『选中的洛雪音源在宿主里不存在』」。
//
// 空正文的条目直接跳过（与 SyncScripts 的老语义一致）。
func AssignScriptFiles(entries []ScriptEntry) []ScriptFile {
	files := make([]ScriptFile, 0, len(entries))
	used := make(map[string]bool, len(entries))
	for _, e := range entries {
		if strings.TrimSpace(e.Body) == "" {
			continue
		}
		base := safeScriptName(e.Name)
		file := base
		if used[file] {
			stem := strings.TrimSuffix(base, ".js")
			tail := idTail(e.ID)
			file = stem + "_" + tail + ".js"
			for i := 2; used[file]; i++ {
				file = fmt.Sprintf("%s_%s_%d.js", stem, tail, i)
			}
		}
		used[file] = true
		files = append(files, ScriptFile{ID: e.ID, File: file, Body: e.Body})
	}
	return files
}

// idTail 取 ID 尾部 6 位（只留字母数字），够区分同名的两个源。
func idTail(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 6 {
		out = out[len(out)-6:]
	}
	if out == "" {
		out = "x"
	}
	return out
}

// SyncScriptFiles 按**已分配好的文件名**把脚本落到宿主要读的目录。
//
// 清目录的语义与 SyncScripts 一致：只清顶层 `*.js`、不递归、不碰其它后缀。
func SyncScriptFiles(dir string, files []ScriptFile) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("空的脚本目录")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".js") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}

	for _, f := range files {
		if strings.TrimSpace(f.Body) == "" || strings.TrimSpace(f.File) == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, f.File), []byte(f.Body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// SyncScripts 把音源脚本正文落到宿主要读的目录（`Dir/*.js`）。
//
// # 为什么必须有这一步
//
// 服务端宿主是一个 **Node 子进程**，它只会 `readFileSync(<Dir>/*.js)` —— 用户的脚本
// 正文却存在**配置**里（`config.CustomSource.Script`，因为前端要拿它去浏览器里执行）。
// 两边之间原先**没有任何桥**：`Config.Dir` 指着一个永远为空的目录。
//
// ⚠️ 2026-10-08 实测确认：在这之前没有任何代码往那个目录写过东西，于是
// 「服务端洛雪宿主」就算被打开也是**零脚本** —— 搜索恒空、洛雪候选永远进不了
// 下载源池。用户报的「我 lx 音乐怎么没有参与到下载」的最后一环就在这里。
//
// # 语义是「同步」而不是「追加」
//
// 先清掉目录里**我们管的** `*.js`，再按当前名单写一遍。不这么做的话，
// 用户删掉/改名的脚本会一直留在目录里继续被搜索 —— 那种「已经删了的源还在出结果」
// 只能靠人发现。
//
// 只清 `*.js`、不递归子目录、不碰其它后缀：这个目录是本应用自己的，
// 但「只删自己认得的」这条底线还是要守。
//
// scripts 的键是脚本名（用它拼文件名），值是正文。空正文会被跳过。
//
// ⚠️ 这个签名按**名字**建键，天生表达不了「两个同名源」—— 需要精确保留同名源
// 的调用方请改用 AssignScriptFiles + SyncScriptFiles（main.go 就是那样做的）。
func SyncScripts(dir string, scripts map[string]string) error {
	names := make([]string, 0, len(scripts))
	for name := range scripts {
		names = append(names, name)
	}
	sort.Strings(names) // 同名冲突时谁覆盖谁是确定的
	entries := make([]ScriptEntry, 0, len(names))
	for _, name := range names {
		entries = append(entries, ScriptEntry{ID: name, Name: name, Body: scripts[name]})
	}
	return SyncScriptFiles(dir, AssignScriptFiles(entries))
}

// ScriptFileName 是脚本名 → 落盘文件名的**唯一**口径（对外导出）。
//
// 为什么必须对外导出：取链时要按名字告诉宿主「只用这几个脚本」，
// 而宿主只认落盘后的文件名。两边各写一遍转换规则，迟早不一致 ——
// 真机就撞上过：配置里叫 `全豆要[聚合音源]`，盘上是 `全豆要_聚合音源_.js`，
// 拼出来的 `全豆要[聚合音源].js` 在宿主里根本不存在。
//
// ⚠️ 它**不**处理同名冲突（那是 AssignScriptFiles 的活）：单个名字没有上下文，
// 判不出该不该加后缀。
func ScriptFileName(name string) string {
	return safeScriptName(name)
}

// safeScriptName 把脚本名变成安全的文件名。
//
// 脚本名是用户可编辑的（导入时能从脚本元信息里取到），里面可能有 `/`、`..`、
// 全角标点 —— 直接拼路径就会写到目录外面去（这是路径穿越，不是洁癖）。
// 认不出的字符统一换成 `_`，再兜一个长度上限。
func safeScriptName(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		s = "source"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		case r > 0x7f: // 中文等：保留（文件名合法，只是非 ASCII）
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		out = "source"
	}
	if len(out) > 80 {
		out = out[:80]
	}
	return out + ".js"
}
