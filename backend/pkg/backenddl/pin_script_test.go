package backenddl

import (
	"context"
	"strings"
	"testing"

	"fn-lx-player/pkg/lxnode"
	"fn-lx-player/pkg/online"
)

// pinLx 记下「这次到底问了哪几个脚本」—— 指定音源的核心是**只问一个**，
// 不是把用户选的排到最前面然后照旧把全部脚本问一遍。
type pinLx struct {
	scripts []string
	calls   int
	// bytesOnResolve 非 0 时改用它作候选字节数（默认 50MB ≈ 无损）。
	// 坏流降档的用例要一个「像 320k 的体积」才能推出低档。
	bytesOnResolve int64
	// unproven 非空时把候选标成「拿不到能下得动的」。
	unproven string
}

func (p *pinLx) Status() map[string]any { return map[string]any{"state": lxnode.StateReady} }
func (p *pinLx) SearchAll(ctx context.Context, keyword string, limit int) ([]lxnode.Song, error) {
	return nil, nil
}
func (p *pinLx) ResolveCandidates(ctx context.Context, source string, info map[string]any, quality string, scripts []string) ([]lxnode.Candidate, error) {
	p.calls++
	p.scripts = append([]string(nil), scripts...)
	size := p.bytesOnResolve
	if size == 0 {
		size = 50 << 20
	}
	return []lxnode.Candidate{{URL: "https://lx/pinned.flac", Bytes: size, Unproven: p.unproven}}, nil
}

type emptyLx struct{}

func (emptyLx) Status() map[string]any { return map[string]any{"state": lxnode.StateReady} }
func (emptyLx) SearchAll(ctx context.Context, keyword string, limit int) ([]lxnode.Song, error) {
	return nil, nil
}
func (emptyLx) ResolveCandidates(ctx context.Context, source string, info map[string]any, quality string, scripts []string) ([]lxnode.Candidate, error) {
	return nil, nil
}

func pinCfg(lx LxHost) FetcherConfig {
	return FetcherConfig{
		Pool:     online.NewPool(fakeTiered{platform: "wy", has: map[string]string{online.TierLossless: "https://native/wy.flac"}}),
		Lx:       lx,
		Channels: func() []string { return []string{"native", "lx", "dl"} },
		Scripts:  func() []string { return []string{"全豆要.js", "星海音乐源.js", "长青SVIP.js"} },
	}
}

// 指定音源后，原生那条即使能给无损也不许走 —— 用户要的就是这一源，
// 「偷偷回退到别的渠道」正是这次需求明令禁止的。
func TestPinScriptOnlyAsksThatScript(t *testing.T) {
	lx := &pinLx{}
	cfg := pinCfg(lx)
	it := Item{Name: "海芋恋", Singer: "萧敬腾", Platform: "wy", PlatformID: "1996896048", Duration: 269, Quality: "highest", PinScript: "星海音乐源.js"}
	list, err := planAttempts(context.Background(), cfg, it)
	if err != nil {
		t.Fatalf("指定音源有候选时不该失败：%v", err)
	}
	if len(list) != 1 || list[0].channel != "lx" {
		t.Fatalf("只该有一条洛雪候选，得到 %+v", list)
	}
	if len(lx.scripts) != 1 || lx.scripts[0] != "星海音乐源.js" {
		t.Fatalf("只该问被钉的那一个脚本，实际问了 %+v", lx.scripts)
	}
}

// 指定的脚本没给出直链：报错要说清是「这个源没给」，不能笼统说所有渠道都没有。
func TestPinScriptErrorNamesTheSource(t *testing.T) {
	cfg := pinCfg(emptyLx{})
	it := Item{Name: "海芋恋", Singer: "萧敬腾", Platform: "wy", PlatformID: "1996896048", Duration: 269, Quality: "highest", PinScript: "星海音乐源.js"}
	_, err := planAttempts(context.Background(), cfg, it)
	if err == nil {
		t.Fatal("指定源没给出直链时该失败")
	}
	if !strings.Contains(err.Error(), "指定的音源") || !strings.Contains(err.Error(), "星海音乐源") {
		t.Fatalf("报错要说清是哪个源没给，得到：%v", err)
	}
}

// 指定音源的任务，能不能下只取决于洛雪宿主 —— 别让原生/外挂池把它「放行」
// 进队列，然后在下载时才发现宿主没开。
func TestCanDownloadPinScriptRequiresLx(t *testing.T) {
	it := Item{Name: "海芋恋", Platform: "wy", PlatformID: "1", PinScript: "星海音乐源.js"}
	cfg := FetcherConfig{
		Pool:     online.NewPool(fakeTiered{platform: "wy", has: map[string]string{online.TierLossless: "https://native/x"}}),
		Channels: func() []string { return []string{"native", "lx"} },
	}
	if cfg.CanDownload(it) {
		t.Fatal("没接洛雪宿主时不该放行指定音源的任务")
	}
	cfg.Lx = &pinLx{}
	if !cfg.CanDownload(it) {
		t.Fatal("宿主就绪后该放行")
	}
}
