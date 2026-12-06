package backenddl

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"fn-lx-player/pkg/config"
	"fn-lx-player/pkg/online"
	"fn-lx-player/pkg/search"
)

// badNativeURL 是「计划里唯一一条候选」的直链：取音时会 403。
type badNativeURL struct{}

func (badNativeURL) Platform() string { return "wy" }
func (badNativeURL) Resolve(ctx context.Context, id string) (*online.Resolved, error) {
	return &online.Resolved{URL: "https://bad-plan/flac", Tier: online.TierLossless, Format: "flac"}, nil
}
func (badNativeURL) ResolveBatch(ctx context.Context, ids []string) (map[string]*online.Resolved, error) {
	return nil, nil
}
func (badNativeURL) ResolveAtTier(ctx context.Context, id, tier string) (*online.Resolved, error) {
	if online.TierRank(tier) > online.TierRank(online.Tier320k) {
		return &online.Resolved{URL: "https://bad-plan/" + tier, Tier: tier, Format: "flac"}, nil
	}
	return &online.Resolved{URL: "https://bad-plan/" + tier, Tier: tier, Format: "mp3"}, nil
}

// goodDLURL 是外挂池那一路：能下，但计划阶段因为「已经拿到最高档」根本没问过它。
type goodDLURL struct{}

func (goodDLURL) Platform() string { return "bodian" }
func (goodDLURL) Resolve(ctx context.Context, id string) (*online.Resolved, error) {
	return &online.Resolved{URL: "https://dl-good/320", Tier: online.Tier320k, Format: "mp3", Bitrate: 320000}, nil
}
func (goodDLURL) ResolveBatch(ctx context.Context, ids []string) (map[string]*online.Resolved, error) {
	return nil, nil
}
func (goodDLURL) ResolveAtTier(ctx context.Context, id, tier string) (*online.Resolved, error) {
	return &online.Resolved{URL: "https://dl-good/" + tier, Tier: tier, Format: "mp3", Bitrate: 320000}, nil
}

// 计划里只剩一条坏直链时，必须补探其余渠道再下 —— 这正是用户说的
// 「换了源还是不行」：不是源不行，是另一条路根本没被问过。
func TestFetchProbesRemainingChannelsAfterPlanFails(t *testing.T) {
	good := filepath.Join(t.TempDir(), "晴天.mp3")

	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		u, _ := p["url"].(string)
		asked = append(asked, u)
		if strings.Contains(u, "dl-good") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{"status": "success", "path": good},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "message": "403 forbidden"})
	}))
	defer srv.Close()

	cfg := FetcherConfig{
		LocalAPI:        srv.URL,
		Pool:            online.NewPool(badNativeURL{}, goodDLURL{}),
		Channels:        func() []string { return []string{"native", "dl"} },
		DownloadSources: func() []string { return []string{"bodian"} },
		QualityMode:     func() string { return config.DownloadQualityFollow },
		Strategy:        func() string { return config.StrategyOrder },
		Searcher: func(keyword, platform string) []search.UnifiedSong {
			if platform != "bodian" {
				return nil
			}
			return []search.UnifiedSong{{Name: "晴天", Singer: "周杰伦", Source: "bodian", Songmid: "b1", Duration: 269}}
		},
	}

	it := Item{Name: "晴天", Singer: "周杰伦", Platform: "wy", PlatformID: "1", Duration: 269, Quality: "highest"}
	res, err := NewFetcher(cfg)(context.Background(), it)
	if err != nil {
		t.Fatalf("补探后应当能下到（实际请求：%v）：%v", asked, err)
	}
	if res.Path != good {
		t.Fatalf("path = %q，期望 %q", res.Path, good)
	}

	hit := false
	for _, u := range asked {
		if strings.Contains(u, "dl-good") {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("没有补探外挂池渠道，实际请求过：%v", asked)
	}
}