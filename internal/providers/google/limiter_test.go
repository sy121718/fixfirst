package google

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiterRejectsWhenWindowFull(t *testing.T) {
	l := NewLimiter(2, time.Minute, time.Now)
	ctx := context.Background()
	if err := l.Acquire(ctx, "site-a"); err != nil {
		t.Fatal(err)
	}
	if err := l.Acquire(ctx, "site-a"); err != nil {
		t.Fatal(err)
	}
	if err := l.Acquire(ctx, "site-a"); err != ErrLimited {
		t.Fatalf("第三次获取 = %v，期望 ErrLimited", err)
	}
	if err := l.Acquire(ctx, "site-b"); err != nil {
		t.Fatalf("不同资源不应共享配额：%v", err)
	}
}

func TestLimiterWindowResets(t *testing.T) {
	now := time.Now()
	l := NewLimiter(1, time.Minute, func() time.Time { return now })
	if err := l.Acquire(context.Background(), "site-a"); err != nil {
		t.Fatal(err)
	}
	if err := l.Acquire(context.Background(), "site-a"); err != ErrLimited {
		t.Fatal("窗口内应被拒绝")
	}
	now = now.Add(time.Minute + time.Second)
	if err := l.Acquire(context.Background(), "site-a"); err != nil {
		t.Fatalf("窗口过期后应放行：%v", err)
	}
}

func TestLimiterRespectsContextCancel(t *testing.T) {
	l := NewLimiter(0, time.Minute, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Acquire(ctx, "site-a"); err == nil {
		t.Fatal("已取消的 context 应返回错误")
	}
}

func TestSingleFlightMergesConcurrentCalls(t *testing.T) {
	var calls atomic.Int32
	g := NewCallGroup[string]()
	fn := func() (string, error) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		return "ok", nil
	}
	results := make(chan string, 8)
	for i := 0; i < 8; i++ {
		go func() { v, _ := g.Do("same", fn); results <- v }()
	}
	for i := 0; i < 8; i++ {
		if got := <-results; got != "ok" {
			t.Fatalf("结果 = %q", got)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("并发调用数 = %d，期望 1", got)
	}
}

func TestSingleFlightDifferentKeysDoNotMerge(t *testing.T) {
	var calls atomic.Int32
	g := NewCallGroup[string]()
	fn := func() (string, error) { calls.Add(1); return "ok", nil }
	g.Do("a", fn)
	g.Do("b", fn)
	if got := calls.Load(); got != 2 {
		t.Fatalf("不同键调用数 = %d，期望 2", got)
	}
}
