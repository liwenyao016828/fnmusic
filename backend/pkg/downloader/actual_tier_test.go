package downloader

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fn-lx-player/pkg/audioext"
)

// writeMP3WithBitrateHeader 造一个首帧标称码率由 index 决定的 mp3。
// mp3NominalKbps 只看第一帧，所以文件体是什么不重要，但长度要过 300KB 校验。
func writeMP3WithBitrateHeader(t *testing.T, path string, hdrByte byte) string {
	t.Helper()
	data := append([]byte{0xff, 0xfb, hdrByte, 0x00}, make([]byte, 600*1024)...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// actualTierBeatsExisting：判据必须是「新文件的**实际**档位严格更高」。
func TestActualTierBeatsExisting(t *testing.T) {
	dir := t.TempDir()
	old320 := writeMP3WithBitrateHeader(t, filepath.Join(dir, "old320.mp3"), 0xe0) // index 14 → 320k
	new128 := writeMP3WithBitrateHeader(t, filepath.Join(dir, "new128.part"), 0x90) // index 9 → 128k

	ok, newTier, oldTier := actualTierBeatsExisting(new128, "mp3", old320)
	if ok {
		t.Fatalf("128k 不该顶掉盘上的 320k（new=%s old=%s）", newTier, oldTier)
	}
	if newTier != audioext.Tier128k || oldTier != audioext.Tier320k {
		t.Fatalf("档位判定不对：new=%q old=%q", newTier, oldTier)
	}

	ok, newTier, oldTier = actualTierBeatsExisting(new128, "flac", old320)
	if !ok {
		t.Fatalf("真无损应当覆盖 320k（new=%s old=%s）", newTier, oldTier)
	}

	// 同档不覆盖
	same := writeMP3WithBitrateHeader(t, filepath.Join(dir, "same320.part"), 0xe0)
	if ok, _, _ := actualTierBeatsExisting(same, "mp3", old320); ok {
		t.Fatal("同档位不该覆盖")
	}
}

// 端到端：请求无损、音源实际回 128k mp3，盘上已有 320k —— 不许把用户的 320k 换成 128k。
//
// 这是 2026-12-03 用户报的「越升级越差」：shouldUpgradeOver 拿**请求的** flac 与
// 盘上的 320k 比，判「该升」，rename 一落盘就变成了 128k。
func TestDownloadKeepsHigherBitrateFileWhenSourceReturnsLower(t *testing.T) {
	outDir := t.TempDir()
	d := newTestDownloader(t, outDir)

	existing := writeMP3WithBitrateHeader(t, filepath.Join(outDir, "周杰伦 - 晴天.mp3"), 0xe0)
	before, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}

	// 音源声称给了 flac，实际是 128k mp3
	low := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 600*1024)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(low)
	}))
	defer srv.Close()

	res, err := d.downloadSingleSong(SongPayload{
		Name: "晴天", Singer: "周杰伦",
		URL: srv.URL + "/a.flac", Quality: "flac", UpgradeIfBetter: true,
	})
	if err != nil {
		t.Fatalf("这种情况不该报错（按已存在收手）: %v", err)
	}
	if res.Status != "already_exists" {
		t.Fatalf("status = %q，期望 already_exists", res.Status)
	}
	if res.Quality != audioext.Tier320k {
		t.Errorf("回报的档位应是盘上那份的 320k，实际 %q", res.Quality)
	}
	if filepath.ToSlash(res.Path) != filepath.ToSlash(existing) {
		t.Errorf("应指回原文件 %q，实际 %q", existing, res.Path)
	}

	after, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("原文件不该被删: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("原 320k 文件被改写了（这正是要防的静默降级）")
	}
	if n := countAudioFiles(t, outDir); n != 1 {
		t.Errorf("目录里应只有 1 个音频文件，实际 %d 个", n)
	}
	// 临时文件要清掉，别把 128k 的半成品留在盘上
	entries, _ := os.ReadDir(outDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("不应残留临时文件：%s", e.Name())
		}
	}
}

// 队列暂停/停止必须真的让下载器停手，并且把半成品留成断点（可续传）。
//
// 以前 downloadSingleSong 用 context.Background()：队列那头 cancel 只断了 wait 循环，
// 服务端还在把整首写完，用户看到的「已停止」和磁盘上的动作是两回事。
func TestDownloadCancelKeepsPartialFile(t *testing.T) {
	head := append([]byte("fLaC"), make([]byte, 128*1024)...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write(head)
		w.(http.Flusher).Flush()
		// 慢慢滴，直到客户端断开（模拟还在传输的长音频）
		for i := 0; i < 200; i++ {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			if _, err := w.Write(make([]byte, 64*1024)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()

	outDir := t.TempDir()
	d := newTestDownloader(t, outDir)
	song := SongPayload{
		Name: "平凡之路", Singer: "朴树", Source: "wy", Songmid: "9",
		URL: srv.URL + "/a.flac", Quality: "flac",
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	defer cancel()

	_, err := d.downloadSingleSongCtx(ctx, song)
	if err == nil {
		t.Fatal("取消之后不该返回成功")
	}
	if !strings.Contains(err.Error(), "已取消") {
		t.Fatalf("错误应说明是取消且保留了断点，实际: %v", err)
	}

	part := partialPath(outDir, "朴树 - 平凡之路", song)
	fi, statErr := os.Stat(part)
	if statErr != nil {
		t.Fatalf("取消时应保留 .part 断点，实际: %v", statErr)
	}
	if fi.Size() == 0 {
		t.Error(".part 应已写入部分内容（不然续传没有意义）")
	}
	if n := countAudioFiles(t, outDir); n != 0 {
		t.Errorf("取消的任务不该落库，实际 %d 个音频文件", n)
	}
}