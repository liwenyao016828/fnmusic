package backenddl

// 下载队列的「排位」与「进度」两条对外契约。
//
// 排位：用户 2026-11-26 口径是「正在下载最前，下一首紧随其后，其余按顺序」。
//   队列自己知道谁是下一条（claimNext 从头扫第一个 pending），所以 queue_pos
//   必须由后端现算并回给前端 —— 前端不许自己猜「按 addedAt 排就是执行顺序」。
//
// 进度：下载器边搬字节边回报（downloader.SetProgressReporter → Queue.SetProgress），
//   队列要把字节数换算成百分比 / 速度 / 剩余时间，并挂到正在下载的那条上。

import (
	"context"
	"testing"
	"time"
)

func TestListAssignsQueuePosInClaimOrder(t *testing.T) {
	release := make(chan struct{})
	q := newTestQueue(t, func(ctx context.Context, it Item) (Result, error) {
		<-release
		return Result{Path: "/music/" + it.Name + ".flac", Quality: "flac"}, nil
	})
	defer close(release)

	if _, _, err := q.Submit([]Item{
		{ClientID: "a", Name: "第一首"},
		{ClientID: "b", Name: "第二首"},
		{ClientID: "c", Name: "第三首"},
	}, false, false); err != nil {
		t.Fatalf("提交：%v", err)
	}
	// 先让队列停着，三条都还是 pending
	items := q.List()
	pos := map[string]int{}
	for _, it := range items {
		pos[it.Name] = it.QueuePos
	}
	if pos["第一首"] != 1 || pos["第二首"] != 2 || pos["第三首"] != 3 {
		t.Fatalf("queue_pos 必须按执行顺序编号：%v", pos)
	}

	// 起来后第一条变成 downloading，它不该再有 queue_pos（已在跑，不排队）
	q.Start()
	t.Cleanup(q.Close)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := q.List()
		var running *Item
		for i := range items {
			if items[i].Status == StatusDownloading {
				running = &items[i]
			}
		}
		if running != nil {
			if running.QueuePos != 0 {
				t.Fatalf("正在下载的任务不该有 queue_pos：%+v", *running)
			}
			// 剩下的 pending 从 1 重新编号（「下一首」永远是 1）
			for _, it := range items {
				if it.Status == StatusPending && it.QueuePos != 1 && it.QueuePos != 2 {
					t.Fatalf("pending 的 queue_pos 应从 1 起：%+v", it)
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("等不到 downloading 状态")
}

func TestSetProgressComputesPercentSpeedAndEta(t *testing.T) {
	q := newTestQueue(t, func(ctx context.Context, it Item) (Result, error) {
		time.Sleep(2 * time.Second)
		return Result{Path: "/music/x.flac"}, nil
	})
	defer q.Close()

	// 两次采样间隔足够大，才能算出速度（SetProgress 内部按 300ms 节流）
	q.SetProgress("bd-x", 100<<20, 200<<20)
	time.Sleep(350 * time.Millisecond)
	q.SetProgress("bd-x", 102<<20, 200<<20)

	info, ok := q.progressOf("bd-x")
	if !ok {
		t.Fatal("应该有进度记录")
	}
	if info.Percent != 51 {
		t.Fatalf("百分比 = %d，期望 51", info.Percent)
	}
	if info.SpeedBps <= 0 {
		t.Fatalf("速度应为正：%d", info.SpeedBps)
	}
	if info.EtaSec <= 0 {
		t.Fatalf("剩余时间应为正：%d", info.EtaSec)
	}
}

func TestSetProgressClampsPercentAndHandlesUnknownTotal(t *testing.T) {
	q := newTestQueue(t, func(ctx context.Context, it Item) (Result, error) {
		time.Sleep(2 * time.Second)
		return Result{Path: "/music/x.flac"}, nil
	})
	defer q.Close()

	// 对端没给 Content-Length：没有百分比，但已下载量要有
	q.SetProgress("bd-y", 500, 0)
	info, ok := q.progressOf("bd-y")
	if !ok {
		t.Fatal("应该有进度记录")
	}
	if info.Percent != 0 || info.Done != 500 {
		t.Fatalf("没有总长时不该编百分比：%+v", info)
	}

	// 有总长但超了（206 续传时常见）：封顶 100
	q.SetProgress("bd-z", 5<<20, 4<<20)
	info, _ = q.progressOf("bd-z")
	if info.Percent != 100 {
		t.Fatalf("百分比应封顶 100，got %d", info.Percent)
	}
}

func TestSetProgressSourceShowsChannelWhileResolving(t *testing.T) {
	q := newTestQueue(t, func(ctx context.Context, it Item) (Result, error) {
		time.Sleep(2 * time.Second)
		return Result{Path: "/music/x.flac"}, nil
	})
	defer q.Close()

	// 刚切到某条源、还没下载任何字节：界面要能显示「正在用哪条源」
	q.SetProgressSource("bd-s", "lx:wy")
	info, ok := q.progressOf("bd-s")
	if !ok || info.Source != "lx:wy" {
		t.Fatalf("切源信息应可见：%+v ok=%v", info, ok)
	}
}