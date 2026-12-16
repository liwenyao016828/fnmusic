package sources

import (
	"os"
	"path/filepath"
	"testing"

	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/lxnode"
)

// 每日成绩单（2026-12-16 用户：「目前的问题是没有被套用的源就没有测速…
// 每天测试所有的源」）：测速目标必须覆盖未启用 / 未被套用的音源。

func TestProbeTargetsCoverInactiveSources(t *testing.T) {
	dir := t.TempDir()
	entries := []lxnode.ScriptEntry{
		{ID: "custom_a", Name: "A", Body: "a"},
		{ID: "custom_b", Name: "B", Body: "b"},
		{ID: "custom_c", Name: "C", Body: "c"},
	}
	if err := lxnode.SyncScriptFiles(dir, lxnode.AssignScriptFiles(entries)); err != nil {
		t.Fatalf("落盘测速脚本失败: %v", err)
	}
	cfg := config.AppConfig{
		CustomSources: []config.CustomSource{
			{ID: "custom_a", Name: "A", Script: "a"},
			{ID: "custom_b", Name: "B", Script: "b"},
			{ID: "custom_c", Name: "C", Script: "c"},
		},
		ActiveSourceIDs: []string{"custom_a"},
	}

	got := ProbeTargetsForConfig(cfg, dir)
	if len(got) != 3 {
		t.Fatalf("三个源都要被测，得到 %d 个: %+v", len(got), got)
	}
	if got[0].ID != "custom_a" {
		t.Fatalf("启用池里的源应排在最前，得到 %v", got[0].ID)
	}
	ids := map[string]bool{}
	for _, tgt := range got {
		ids[tgt.ID] = true
		if tgt.Script == "" {
			t.Fatalf("目标缺脚本文件名: %+v", tgt)
		}
		if _, err := os.Stat(filepath.Join(dir, tgt.Script)); err != nil {
			t.Fatalf("目标脚本应已落盘: %v", err)
		}
	}
	if !ids["custom_b"] || !ids["custom_c"] {
		t.Fatalf("未套用的源也必须被测，得到 %v", ids)
	}
}

func TestProbeTargetsSkipEmptyScriptAndMissingFile(t *testing.T) {
	dir := t.TempDir()
	entries := []lxnode.ScriptEntry{{ID: "custom_a", Name: "A", Body: "a"}}
	if err := lxnode.SyncScriptFiles(dir, lxnode.AssignScriptFiles(entries)); err != nil {
		t.Fatalf("落盘测速脚本失败: %v", err)
	}
	cfg := config.AppConfig{
		CustomSources: []config.CustomSource{
			{ID: "custom_a", Name: "A", Script: "a"},
			{ID: "custom_b", Name: "B", Script: ""},  // 空脚本：宿主里没东西可跑
			{ID: "custom_c", Name: "C", Script: "c"}, // 目录里没有文件：探了只会记假失败
		},
	}
	got := ProbeTargetsForConfig(cfg, dir)
	if len(got) != 1 || got[0].ID != "custom_a" {
		t.Fatalf("只应收录真正落盘的源，得到 %+v", got)
	}
}
