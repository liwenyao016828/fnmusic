package lxnode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 脚本落盘这一步（见 sync.go）。
//
// 它原先**完全不存在**，而缺口是静默的：宿主是 Node 子进程、只读 `<Dir>/*.js`，
// 目录空着就等于「服务端洛雪零脚本」，界面上没有任何提示。

func TestSyncScriptsWritesAndCleans(t *testing.T) {
	dir := t.TempDir()

	if err := SyncScripts(dir, map[string]string{"全豆要": "// A", "qsvip": "// B"}); err != nil {
		t.Fatalf("首次同步失败：%v", err)
	}
	got := readDir(t, dir)
	if len(got) != 2 {
		t.Fatalf("应落 2 个脚本，得到 %v", got)
	}

	// 同步语义：删掉的脚本不能留在目录里继续被搜索
	if err := SyncScripts(dir, map[string]string{"qsvip": "// B2"}); err != nil {
		t.Fatalf("二次同步失败：%v", err)
	}
	got = readDir(t, dir)
	if len(got) != 1 || got[0] != "qsvip.js" {
		t.Fatalf("删掉的脚本应被清掉，得到 %v", got)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "qsvip.js"))
	if string(body) != "// B2" {
		t.Fatalf("正文应被覆盖成新的，得到 %q", body)
	}
}

// 空正文跳过；其它后缀与子目录不动（只删自己认得的）。
func TestSyncScriptsKeepsForeignFilesAndSkipsEmpty(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "inner.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := SyncScripts(dir, map[string]string{"ok": "// ok", "empty": "   "}); err != nil {
		t.Fatalf("同步失败：%v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("不该动非 .js 文件：%v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, "inner.js")); err != nil {
		t.Fatalf("不该递归进子目录：%v", err)
	}
	if got := readDir(t, dir); len(got) != 1 || got[0] != "ok.js" {
		t.Fatalf("空正文应跳过，得到 %v", got)
	}
}

// 脚本名可能带路径分隔符 —— 直接拼路径就是路径穿越。
func TestSafeScriptNameBlocksTraversal(t *testing.T) {
	for name, want := range map[string]string{
		"../evil": "_evil.js", // `/`→`_` 再去掉首尾的点，结果里不可能出现 `..`
		"a/b":     "a_b.js",
		"..":      "source.js",
		"":        "source.js",
		"全豆要-聚合":  "全豆要-聚合.js",
	} {
		if got := safeScriptName(name); got != want {
			t.Fatalf("脚本名 %q：期望 %q，得到 %q", name, want, got)
		}
	}
	if got := safeScriptName("../evil"); filepath.Base(got) != got {
		t.Fatalf("结果里不该再有路径分隔符：%q", got)
	}
}

func readDir(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range es {
		// 只数我们管的 .js —— 目录里允许有别的文件（见另一个用例）
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".js") {
			out = append(out, e.Name())
		}
	}
	return out
}

// TestAssignScriptFilesDisambiguatesSameName 盯的是真机 2026-12-02 报的那条
// 「导入的音源，更新后就消失了」。
//
// 根因：落盘时按**脚本名**建 map。配置里两个源都叫「全豆要[聚合音源]」时，
// 后一份把前一份覆盖掉，于是 6 个源只落成 5 个脚本 —— 每次重启（也就是每次
// 应用更新）宿主里都少一个。名字会撞，ID 不会。
func TestAssignScriptFilesDisambiguatesSameName(t *testing.T) {
	entries := []ScriptEntry{
		{ID: "custom_aaaa1111", Name: "全豆要[聚合音源]", Body: "// A"},
		{ID: "custom_bbbb2222", Name: "全豆要[聚合音源]", Body: "// B"},
	}
	files := AssignScriptFiles(entries)
	if len(files) != 2 {
		t.Fatalf("两个源都该有文件，得到 %d 个：%+v", len(files), files)
	}
	if files[0].File == files[1].File {
		t.Fatalf("同名的两个源落成了同一个文件 %q", files[0].File)
	}
	// 第一个保留干净的文件名，老用户的路径不变
	if files[0].File != "全豆要_聚合音源_.js" {
		t.Fatalf("第一个应保留干净文件名，得到 %q", files[0].File)
	}
	if !strings.Contains(files[1].File, "2222") {
		t.Fatalf("撞名的那个应带上 id 尾号，得到 %q", files[1].File)
	}

	// 落盘后两个文件都在，正文各是各的（别再互相覆盖）
	dir := t.TempDir()
	if err := SyncScriptFiles(dir, files); err != nil {
		t.Fatalf("落盘失败：%v", err)
	}
	for _, f := range files {
		body, err := os.ReadFile(filepath.Join(dir, f.File))
		if err != nil {
			t.Fatalf("文件 %q 没落下来：%v", f.File, err)
		}
		if string(body) != f.Body {
			t.Fatalf("文件 %q 正文不对：%q", f.File, body)
		}
	}
	if got := readDir(t, dir); len(got) != 2 {
		t.Fatalf("目录里应有 2 个脚本，得到 %v", got)
	}
}

// 不撞名时行为与老口径完全一致（只有一份就只有一个文件、名字干净）。
func TestAssignScriptFilesKeepsCleanNameWhenUnique(t *testing.T) {
	files := AssignScriptFiles([]ScriptEntry{
		{ID: "custom_x", Name: "全豆要", Body: "// A"},
		{ID: "custom_y", Name: "  ", Body: ""}, // 空正文跳过，也不该占名额
	})
	if len(files) != 1 || files[0].File != "全豆要.js" {
		t.Fatalf("应只有一个 全豆要.js，得到 %+v", files)
	}
}
