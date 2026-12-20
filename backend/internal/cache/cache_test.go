package cache

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"swplatform/internal/config"
)

func TestOpenDefaultsToMemory(t *testing.T) {
	s, err := Open(config.Config{})
	if err != nil {
		t.Fatalf("未配置 RedisAddr 时应回退内存模式，实际错误: %v", err)
	}
	defer func() { _ = s.Close() }()
	if s.Mode() != "memory" {
		t.Fatalf("期望模式 memory，实际 %s", s.Mode())
	}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("内存模式 Ping 应成功: %v", err)
	}
}

func TestMemoryGetSetTTLExpiry(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	if err := s.Set(ctx, "k1", "v1", 60*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	val, ok, err := s.Get(ctx, "k1")
	if err != nil || !ok || val != "v1" {
		t.Fatalf("期望命中 v1，实际 val=%q ok=%v err=%v", val, ok, err)
	}
	time.Sleep(80 * time.Millisecond)
	val, ok, err = s.Get(ctx, "k1")
	if err != nil || ok || val != "" {
		t.Fatalf("过期后应未命中，实际 val=%q ok=%v err=%v", val, ok, err)
	}
}

func TestMemoryIncrWindowReset(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	for i := int64(1); i <= 3; i++ {
		n, err := s.IncrWindow(ctx, "rate:u1", 80*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if n != i {
			t.Fatalf("期望计数 %d，实际 %d", i, n)
		}
	}
	time.Sleep(100 * time.Millisecond)
	n, err := s.IncrWindow(ctx, "rate:u1", 80*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("窗口过期后应重置为 1，实际 %d", n)
	}
}

func TestMemorySetNX(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	ok, err := s.SetNX(ctx, "lock:1", "a", 60*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("首次 SetNX 应成功，实际 ok=%v err=%v", ok, err)
	}
	ok, err = s.SetNX(ctx, "lock:1", "b", 60*time.Millisecond)
	if err != nil || ok {
		t.Fatalf("未过期重复 SetNX 应失败，实际 ok=%v err=%v", ok, err)
	}
	val, found, err := s.Get(ctx, "lock:1")
	if err != nil || !found || val != "a" {
		t.Fatalf("原值不应被覆盖，实际 val=%q found=%v err=%v", val, found, err)
	}
	time.Sleep(80 * time.Millisecond)
	ok, err = s.SetNX(ctx, "lock:1", "c", 60*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("过期后 SetNX 应再次成功，实际 ok=%v err=%v", ok, err)
	}
}

func TestMemoryDelAndDelPrefix(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	_ = s.Set(ctx, "auth:scope:1:0", "a", time.Minute)
	_ = s.Set(ctx, "auth:scope:2:0", "b", time.Minute)
	_ = s.Set(ctx, "auth:role:admin", "c", time.Minute)
	_ = s.Set(ctx, "other:1", "d", time.Minute)

	if err := s.DelPrefix(ctx, "auth:scope:"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "auth:scope:1:0"); ok {
		t.Fatal("auth:scope:1:0 应已被清理")
	}
	if _, ok, _ := s.Get(ctx, "auth:scope:2:0"); ok {
		t.Fatal("auth:scope:2:0 应已被清理")
	}
	if _, ok, _ := s.Get(ctx, "auth:role:admin"); !ok {
		t.Fatal("auth:role:admin 不应被清理")
	}
	if err := s.Del(ctx, "auth:role:admin"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "auth:role:admin"); ok {
		t.Fatal("auth:role:admin 应已被 Del 删除")
	}
	if _, ok, _ := s.Get(ctx, "other:1"); !ok {
		t.Fatal("other:1 不应受影响")
	}
}

func TestMemoryJSONRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	type sample struct {
		Name string `json:"name"`
		IDs  []uint `json:"ids"`
	}
	want := sample{Name: "金湖水厂", IDs: []uint{1, 2, 3}}
	if err := s.SetJSON(ctx, "obj:1", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	var got sample
	ok, err := s.GetJSON(ctx, "obj:1", &got)
	if err != nil || !ok {
		t.Fatalf("期望 JSON 命中，实际 ok=%v err=%v", ok, err)
	}
	if got.Name != want.Name || len(got.IDs) != 3 || got.IDs[2] != 3 {
		t.Fatalf("JSON 往返结果不一致: got=%+v want=%+v", got, want)
	}
	ok, err = s.GetJSON(ctx, "obj:missing", &got)
	if err != nil || ok {
		t.Fatalf("缺失键应返回 false, nil，实际 ok=%v err=%v", ok, err)
	}
}

func TestMemoryConcurrency(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	const workers = 16
	const loops = 50
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < loops; i++ {
				key := fmt.Sprintf("k:%d:%d", id, i%5)
				_ = s.Set(ctx, key, "v", 200*time.Millisecond)
				_, _, _ = s.Get(ctx, key)
				_, _ = s.IncrWindow(ctx, "shared:counter", time.Second)
				_, _ = s.SetNX(ctx, fmt.Sprintf("nx:%d", i%3), "1", 50*time.Millisecond)
			}
		}(w)
	}
	wg.Wait()
	val, ok, err := s.Get(ctx, "shared:counter")
	if err != nil || !ok {
		t.Fatalf("并发计数键丢失: ok=%v err=%v", ok, err)
	}
	if val != fmt.Sprintf("%d", workers*loops) {
		t.Fatalf("并发计数不一致: got=%s want=%d", val, workers*loops)
	}
}

func TestMemoryPubSubBroadcastAndCleanup(t *testing.T) {
	s := NewMemory()
	// nil / 空频道 / nil 回调安全返回
	var nilStore *Store
	if err := nilStore.Publish(context.Background(), "ch", []byte("x")); err != nil {
		t.Fatalf("nil Store Publish 不应报错: %v", err)
	}
	if err := nilStore.Subscribe(context.Background(), "ch", func([]byte) {}); err != nil {
		t.Fatalf("nil Store Subscribe 不应报错: %v", err)
	}
	if err := s.Publish(context.Background(), "", []byte("x")); err != nil {
		t.Fatalf("空频道 Publish 不应报错: %v", err)
	}
	if err := s.Subscribe(context.Background(), "", func([]byte) {}); err != nil {
		t.Fatalf("空频道 Subscribe 不应报错: %v", err)
	}
	if err := s.Subscribe(context.Background(), "ch", nil); err != nil {
		t.Fatalf("nil onMsg Subscribe 不应报错: %v", err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()

	got1 := make(chan string, 4)
	got2 := make(chan string, 4)
	var done1, done2 sync.WaitGroup
	done1.Add(1)
	done2.Add(1)

	go func() {
		defer done1.Done()
		_ = s.Subscribe(ctx1, "sw:test:events", func(b []byte) {
			got1 <- string(b)
		})
	}()
	go func() {
		defer done2.Done()
		_ = s.Subscribe(ctx2, "sw:test:events", func(b []byte) {
			got2 <- string(b)
		})
	}()

	waitSubs := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			s.mu.RLock()
			n := len(s.subs["sw:test:events"])
			s.mu.RUnlock()
			if n == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		s.mu.RLock()
		n := len(s.subs["sw:test:events"])
		s.mu.RUnlock()
		t.Fatalf("期望订阅数 %d，实际 %d", want, n)
	}
	waitSubs(2)

	payload := []byte("hello-pubsub")
	if err := s.Publish(context.Background(), "sw:test:events", payload); err != nil {
		t.Fatalf("Publish 失败: %v", err)
	}
	// 发布后立刻修改原切片，验证订阅方收到的为独立副本
	payload[0] = 'X'

	for i, ch := range []chan string{got1, got2} {
		select {
		case msg := <-ch:
			if msg != "hello-pubsub" {
				t.Fatalf("订阅者 %d 收到异常内容: got=%q want=%q", i+1, msg, "hello-pubsub")
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("订阅者 %d 未收到广播消息", i+1)
		}
	}

	// 取消订阅者 1 后应不再收到新消息且订阅表收缩为 1
	cancel1()
	done1.Wait()
	waitSubs(1)

	if err := s.Publish(context.Background(), "sw:test:events", []byte("after-cancel")); err != nil {
		t.Fatalf("二次 Publish 失败: %v", err)
	}
	select {
	case msg := <-got2:
		if msg != "after-cancel" {
			t.Fatalf("订阅者 2 收到异常内容: %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("订阅者 2 未收到二次消息")
	}
	select {
	case msg := <-got1:
		t.Fatalf("已取消的订阅者 1 不应再收到消息: %q", msg)
	case <-time.After(50 * time.Millisecond):
	}

	// 取消订阅者 2 后频道 map 应被彻底清理
	cancel2()
	done2.Wait()
	s.mu.RLock()
	_, exists := s.subs["sw:test:events"]
	s.mu.RUnlock()
	if exists {
		t.Fatal("全部取消订阅后 subs 中不应残留频道键")
	}
}

func TestMemoryPubSubNonBlockingOnFullBuffer(t *testing.T) {
	s := NewMemory()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	block := make(chan struct{})
	var entered atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = s.Subscribe(ctx, "sw:test:full", func([]byte) {
			entered.Store(true)
			<-block
		})
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.RLock()
		n := len(s.subs["sw:test:full"])
		s.mu.RUnlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for i := 0; i < 64; i++ {
		if err := s.Publish(context.Background(), "sw:test:full", []byte("burst")); err != nil {
			t.Fatalf("队列满时 Publish 应非阻塞返回 nil: %v", err)
		}
	}
	if !entered.Load() {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	close(block)
	wg.Wait()
}
