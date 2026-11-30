package downloader

// 下载进度上报的单测。
//
// 盯的是「界面上那条进度条会不会动」：
//   - 回调拿到的是**整个文件**的进度（base + 本轮写入），不是这一轮请求的量；
//   - 没给 key（外部调用方 / 老调用路径）时行为与 io.Copy 完全一致，且不打回调；
//   - 上报是节流的，几十 MB 的文件不会把队列锁打爆。

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"
)

type progressSink struct {
	mu    sync.Mutex
	calls []struct {
		key   string
		done  int64
		total int64
	}
}

func (s *progressSink) fn(key string, done, total int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, struct {
		key   string
		done  int64
		total int64
	}{key, done, total})
}

func (s *progressSink) snapshot() []struct {
	key   string
	done  int64
	total int64
} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]struct {
		key   string
		done  int64
		total int64
	}{}, s.calls...)
}

func withProgressReporter(t *testing.T, s *progressSink) {
	t.Helper()
	SetProgressReporter(s.fn)
	t.Cleanup(func() { SetProgressReporter(nil) })
}

func TestCopyWithProgressReportsWholeFileTotal(t *testing.T) {
	var sink progressSink
	withProgressReporter(t, &sink)

	var dst bytes.Buffer
	src := bytes.NewReader(bytes.Repeat([]byte("x"), 1<<20))
	// base=100：模拟续传前已有 100 字节，界面上应是 100+本轮
	n, err := copyWithProgress(&dst, src, "bd-1", 100, 100+(1<<20))
	if err != nil || n != 1<<20 {
		t.Fatalf("copyWithProgress = %d, %v", n, err)
	}
	calls := sink.snapshot()
	if len(calls) == 0 {
		t.Fatal("必须有进度回调")
	}
	last := calls[len(calls)-1]
	if last.key != "bd-1" || last.done != 100+(1<<20) || last.total != 100+(1<<20) {
		t.Fatalf("最后一次回调应是整文件进度：%+v", last)
	}
	if dst.Len() != 1<<20 {
		t.Fatalf("写入字节数不对：%d", dst.Len())
	}
}

func TestCopyWithProgressWithoutKeyIsPlainCopy(t *testing.T) {
	var sink progressSink
	withProgressReporter(t, &sink)

	payload := bytes.Repeat([]byte("y"), 4096)
	var dst bytes.Buffer
	n, err := copyWithProgress(&dst, bytes.NewReader(payload), "", 0, int64(len(payload)))
	if err != nil || n != int64(len(payload)) || dst.Len() != len(payload) {
		t.Fatalf("无 key 时语义要与 io.Copy 一致：n=%d err=%v len=%d", n, err, dst.Len())
	}
	if len(sink.snapshot()) != 0 {
		t.Fatal("没有 key 就不该上报（外部调用方不传 progress_key）")
	}
}

func TestCopyWithProgressThrottles(t *testing.T) {
	var sink progressSink
	withProgressReporter(t, &sink)

	// 8MB：按 200ms 节流，短时间内的回调次数应远小于读次数（64KB 一块 = 128 次读）
	payload := bytes.Repeat([]byte("z"), 8<<20)
	var dst bytes.Buffer
	start := time.Now()
	if _, err := copyWithProgress(&dst, bytes.NewReader(payload), "bd-2", 0, int64(len(payload))); err != nil {
		t.Fatal(err)
	}
	calls := sink.snapshot()
	if len(calls) == 0 {
		t.Fatal("至少要上报一次（结束时会补报）")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("拷贝太慢：%v", elapsed)
	}
	if len(calls) > 128 {
		t.Fatalf("节流没生效：%d 次回调", len(calls))
	}
}

type failWriter struct{ after int }

func (w *failWriter) Write(p []byte) (int, error) {
	if w.after <= 0 {
		return 0, errors.New("disk full")
	}
	n := len(p)
	if n > w.after {
		n = w.after
	}
	w.after -= n
	return n, nil
}

func TestCopyWithProgressReportsOnWriteError(t *testing.T) {
	var sink progressSink
	withProgressReporter(t, &sink)

	var w failWriter
	_, err := copyWithProgress(&w, bytes.NewReader(bytes.Repeat([]byte("q"), 1<<20)), "bd-3", 0, 1<<20)
	if err == nil {
		t.Fatal("写失败要把错误传出去")
	}
	calls := sink.snapshot()
	if len(calls) == 0 {
		t.Fatal("出错时也要报一次，否则界面永远停在旧进度上")
	}
}