package downloader

// 下载进度上报（2026-11-26 用户：「「正在下载」标签：在现有标签后增加渠道、
// 下载进度、预计时间等常见信息。」）
//
// 为什么用「包级回调 + key」而不是把进度塞进返回值：真正在搬字节的是这里
// （io.Copy 那一段），而调用方是后端的下载队列 —— 队列在**等**这次调用返回，
// 期间拿不到任何中间状态。要让界面看到 30%，只能在搬字节的同时往外报。
//
// key 由调用方给（队列用它自己的任务 id）：本包不认识队列，也不该认识。

import (
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ProgressFunc 是进度回调。done 是已写入字节，total 是 Content-Length
//（0 表示对端没给长度 —— 此时无法算百分比，界面只显示已下载量）。
type ProgressFunc func(key string, done, total int64)

var (
	progressMu sync.RWMutex
	progressFn ProgressFunc
)

// SetProgressReporter 注册进度回调（nil = 关掉）。后端启动时接上队列。
func SetProgressReporter(fn ProgressFunc) {
	progressMu.Lock()
	progressFn = fn
	progressMu.Unlock()
}

func reportProgress(key string, done, total int64) {
	if key == "" {
		return
	}
	progressMu.RLock()
	fn := progressFn
	progressMu.RUnlock()
	if fn != nil {
		fn(key, done, total)
	}
}

// progressEvery 是上报节流间隔。
//
// 每写一次就回调会把队列的锁打爆（几十 MB 的文件能有上千次写），而界面上
// 一秒刷新一次已经够顺眼了；200ms 让「突然卡住」也能在一秒内被看见。
const progressEvery = 200 * time.Millisecond

// copyWithProgress 边搬字节边按节流上报进度。
//
// 语义与 io.Copy 一致：返回本轮写入字节数与错误。base 是「续传前已有的字节」，
// total 是**整个文件**的目标大小（含 base）—— 界面上要的是「这首下到哪了」，
// 不是「这一轮请求下了多少」。
func copyWithProgress(dst io.Writer, src io.Reader, key string, base, total int64) (int64, error) {
	if key == "" {
		return io.Copy(dst, src)
	}
	buf := make([]byte, 64<<10)
	var written int64
	last := time.Now()
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			w, werr := dst.Write(buf[:n])
			written += int64(w)
			if werr != nil {
				reportProgress(key, base+written, total)
				return written, werr
			}
			if time.Since(last) >= progressEvery {
				last = time.Now()
				reportProgress(key, base+written, total)
			}
		}
		if rerr != nil {
			reportProgress(key, base+written, total)
			if rerr == io.EOF {
				return written, nil
			}
			return written, rerr
		}
	}
}

// progressSeq 只用于测试断言「回调确实被调过多次」，生产逻辑不读它。
var progressSeq atomic.Int64
