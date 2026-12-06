package audioext

import (
	"os"
	"path/filepath"
	"testing"
)

// TierOfFileAs 存在的理由：下载器的临时文件叫 `.xxx.tag.part`，按扩展名判会被
// 兜底成 320k；升级前复核必须按**魔数嗅出来的真容器**判，否则「源实际给 128k」
// 会被当成「一样好」，把用户的 320k 换掉。
func TestTierOfFileAsUsesExplicitExt(t *testing.T) {
	dir := t.TempDir()
	// MPEG1 Layer III、bitrate index 9 → 128kbps
	p := filepath.Join(dir, ".朴树 - 平凡之路.abc123.part")
	head := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 8*1024)...)
	if err := os.WriteFile(p, head, 0o644); err != nil {
		t.Fatal(err)
	}

	if got := TierOfFileAs(p, ".mp3"); got != Tier128k {
		t.Fatalf("按 mp3 判应为 %q，得到 %q", Tier128k, got)
	}
	if got := TierOfFileAs(p, "mp3"); got != Tier128k {
		t.Fatalf("ext 不带点也要认，得到 %q", got)
	}
	if got := TierOfFileAs(p, "flac"); got != TierLossless {
		t.Fatalf("按 flac 判应为无损，得到 %q", got)
	}
	// 没给 ext 的老入口行为不变：.part 仍是兜底档位。
	if got := TierOfFile(p); got != Tier320k {
		t.Fatalf("TierOfFile(.part) 应保持原有兜底 %q，得到 %q", Tier320k, got)
	}
}