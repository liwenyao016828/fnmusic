package sources

import (
	"os"
	"path/filepath"
	"strings"

	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/lxnode"
)

// ProbeTargetsForConfig 列出服务端自动测速要探的源。
//
// 与下载用的宿主不同，测速必须覆盖**所有**有脚本的音源：没被套用的源拿不到
// 样本，4 点重排就永远只能在当前池里打转 —— 好源上不来、坏源下不去
// （用户 2026-12-16）。调用方负责把全部脚本同步进 dir（测速专用宿主目录）。
//
// 只收在 dir 里真有文件的源：脚本正文为空 / 没落盘的探了只会得到「脚本不存在」，
// 记进账本等于凭空造失败。
func ProbeTargetsForConfig(cfg config.AppConfig, dir string) []ProbeTarget {
	byID := make(map[string]config.CustomSource, len(cfg.CustomSources))
	entries := make([]lxnode.ScriptEntry, 0, len(cfg.CustomSources))
	for _, cs := range cfg.CustomSources {
		if strings.TrimSpace(cs.Script) == "" || strings.TrimSpace(cs.Name) == "" {
			continue
		}
		byID[cs.ID] = cs
		entries = append(entries, lxnode.ScriptEntry{ID: cs.ID, Name: cs.Name, Body: cs.Script})
	}
	files := make(map[string]string, len(entries))
	for _, f := range lxnode.AssignScriptFiles(entries) {
		files[f.ID] = f.File
	}

	out := make([]ProbeTarget, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		cs, ok := byID[id]
		if !ok {
			return
		}
		file := files[id]
		if file == "" {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			return
		}
		out = append(out, ProbeTarget{ID: id, Name: cs.Name, Script: file})
	}
	// 池内先探：一轮跑到一半被打断时，先保住正在用的源的成绩。
	for _, id := range cfg.ActiveIDs() {
		add(id)
	}
	for _, cs := range cfg.CustomSources {
		add(cs.ID)
	}
	return out
}
