package backenddl

// 下载调度策略（轮询 / 随机 / 负载均衡）的单测。
//
// 盯三件事：
//   - 顺序策略完全不改顺序（老行为必须原样保留）；
//   - 轮询是「每首换一条起点」，一整轮下来每条渠道都当过一次排头；
//   - 负载均衡把最近状态好的渠道提前，但**只排顺序、不丢渠道**。

import (
	"errors"
	"testing"
	"time"

	"fn-lx-player/pkg/config"
)

func strategyCfg(s string, h *SourceHealth) FetcherConfig {
	return FetcherConfig{
		Strategy: func() string { return s },
		Health:   h,
	}
}

func TestApplyStrategyOrderKeepsChannels(t *testing.T) {
	cfg := strategyCfg(config.StrategyOrder, nil)
	in := []string{config.DLChannelNative, config.DLChannelLx, config.DLChannelMusicDL}
	got := cfg.applyStrategy(in)
	for i := range in {
		if got[i] != in[i] {
			t.Fatalf("顺序策略不该改顺序：got %v want %v", got, in)
		}
	}
}

func TestApplyStrategyLeavesSingleChannelAlone(t *testing.T) {
	for _, s := range []string{config.StrategyRoundRobin, config.StrategyRandom, config.StrategyBalance} {
		cfg := strategyCfg(s, nil)
		got := cfg.applyStrategy([]string{config.DLChannelNative})
		if len(got) != 1 || got[0] != config.DLChannelNative {
			t.Fatalf("%s：只有一条渠道时应原样返回，got %v", s, got)
		}
	}
}

func TestApplyStrategyRoundRobinRotatesStart(t *testing.T) {
	cfg := strategyCfg(config.StrategyRoundRobin, nil)
	in := []string{config.DLChannelNative, config.DLChannelLx, config.DLChannelMusicDL}
	seen := map[string]bool{}
	for i := 0; i < len(in); i++ {
		got := cfg.applyStrategy(in)
		if len(got) != len(in) {
			t.Fatalf("轮询不能增减渠道：got %v", got)
		}
		seen[got[0]] = true
		// 元素集合必须不变（只是旋转）
		have := map[string]int{}
		for _, c := range got {
			have[c]++
		}
		for _, c := range in {
			if have[c] != 1 {
				t.Fatalf("轮询后渠道集合变了：got %v want %v", got, in)
			}
		}
	}
	if len(seen) != len(in) {
		t.Fatalf("跑满一轮应该每条渠道都当过排头，实际只有 %v", seen)
	}
}

func TestApplyStrategyRandomKeepsAllChannels(t *testing.T) {
	cfg := strategyCfg(config.StrategyRandom, nil)
	in := []string{config.DLChannelNative, config.DLChannelLx, config.DLChannelMusicDL}
	for i := 0; i < 20; i++ {
		got := cfg.applyStrategy(in)
		have := map[string]int{}
		for _, c := range got {
			have[c]++
		}
		for _, c := range in {
			if have[c] != 1 {
				t.Fatalf("随机不能丢渠道：got %v", got)
			}
		}
	}
}

func TestApplyStrategyBalancePrefersHealthyChannel(t *testing.T) {
	h := NewSourceHealth(nil)
	now := time.Now()
	h.now = func() time.Time { return now }
	// 原生连成功，外挂池连失败（第二次就冷却）
	h.Note("wy", nil)
	h.Note("wy", nil)
	h.Note("mg", errors.New("i/o timeout"))
	h.Note("mg", errors.New("i/o timeout"))

	cfg := strategyCfg(config.StrategyBalance, h)
	in := []string{config.DLChannelMusicDL, config.DLChannelNative, config.DLChannelLx}
	got := cfg.applyStrategy(in)
	if got[0] != config.DLChannelNative {
		t.Fatalf("负载均衡应把状态最好的渠道排前，got %v", got)
	}
	// 仍然三条都在：排序不等于丢弃
	if len(got) != len(in) {
		t.Fatalf("负载均衡不能丢渠道：got %v", got)
	}
}

// 洛雪伪源（lx:wy）不能混进外挂池的评分里，否则洛雪脚本挂了会让 musicdl 渠道
// 被一起降权。
func TestBalanceScoreSeparatesLxFromMusicDL(t *testing.T) {
	h := NewSourceHealth(nil)
	now := time.Now()
	h.now = func() time.Time { return now }
	h.Note("lx:wy", errors.New("i/o timeout"))
	h.Note("lx:wy", errors.New("i/o timeout"))
	h.Note("mg", nil)

	snap := map[string]SourceStatus{}
	for _, s := range h.Snapshot() {
		snap[s.ID] = s
	}
	base := func(id string) int {
		switch id {
		case config.DLChannelLx:
			return -1
		case config.DLChannelMusicDL:
			return -2
		}
		return 0
	}
	if score := channelBalanceScore(config.DLChannelMusicDL, snap, base); score <= -10 {
		t.Fatalf("musicdl 渠道不该被洛雪的失败拖下去，score=%d", score)
	}
	if score := channelBalanceScore(config.DLChannelLx, snap, base); score > -5 {
		t.Fatalf("洛雪渠道自己坏了就该低分，score=%d", score)
	}
}