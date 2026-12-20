// Package cache 提供 Redis 与线程安全内存 TTL 双模式缓存底座
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/internal/config"

	"github.com/redis/go-redis/v9"
)

const (
	modeRedis  = "redis"
	modeMemory = "memory"

	redisPingAttempts = 3
	redisPingTimeout  = 3 * time.Second
	memSweepInterval  = 256
)

var incrWindowScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 or redis.call('PTTL', KEYS[1]) < 0 then
	redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return n
`)

type memEntry struct {
	val       string
	expiresAt time.Time // 零值表示永不过期
}

func (e memEntry) expired(now time.Time) bool {
	return !e.expiresAt.IsZero() && !now.Before(e.expiresAt)
}

// Store 统一封装 Redis 或纯内存 TTL 缓存操作。
type Store struct {
	mode string
	rdb  *redis.Client

	mu     sync.RWMutex
	items  map[string]memEntry
	writes uint64
	subs   map[string]map[chan []byte]struct{}
}

// Open 根据配置创建缓存实例：
// 配置了 RedisAddr 时连接 Redis 并最多重试 3 次 Ping；未配置时返回内存 TTL 实现。
func Open(cfg config.Config) (*Store, error) {
	addr := strings.TrimSpace(cfg.RedisAddr)
	if addr == "" {
		return NewMemory(), nil
	}
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     cfg.RedisPassword,
		DB:           cfg.RedisDB,
		DialTimeout:  redisPingTimeout,
		ReadTimeout:  redisPingTimeout,
		WriteTimeout: redisPingTimeout,
	})
	var lastErr error
	for attempt := 1; attempt <= redisPingAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), redisPingTimeout)
		lastErr = client.Ping(ctx).Err()
		cancel()
		if lastErr == nil {
			return &Store{mode: modeRedis, rdb: client}, nil
		}
		if attempt < redisPingAttempts {
			time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
		}
	}
	_ = client.Close()
	return nil, fmt.Errorf("连接 Redis 失败（地址 %s，已重试 %d 次）: %w", addr, redisPingAttempts, lastErr)
}

// NewMemory 创建纯 Go 线程安全内存 TTL 缓存，供单测与默认回退使用。
func NewMemory() *Store {
	return &Store{
		mode:  modeMemory,
		items: make(map[string]memEntry),
	}
}

// Mode 返回当前缓存模式："redis" 或 "memory"。
func (s *Store) Mode() string {
	if s == nil {
		return modeMemory
	}
	return s.mode
}

// Ping 检测缓存连通性；内存模式恒返回 nil。
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.mode != modeRedis {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.rdb.Ping(ctx).Err()
}

// Close 释放底层连接资源。
func (s *Store) Close() error {
	if s == nil || s.mode != modeRedis || s.rdb == nil {
		return nil
	}
	return s.rdb.Close()
}

// Get 读取键值，不存在或已过期时返回 ("", false, nil)。
func (s *Store) Get(ctx context.Context, key string) (string, bool, error) {
	if s == nil {
		return "", false, nil
	}
	if s.mode == modeRedis {
		val, err := s.rdb.Get(ctx, key).Result()
		if errors.Is(err, redis.Nil) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		return val, true, nil
	}
	now := time.Now()
	s.mu.RLock()
	e, ok := s.items[key]
	s.mu.RUnlock()
	if !ok {
		return "", false, nil
	}
	if e.expired(now) {
		s.mu.Lock()
		if cur, exists := s.items[key]; exists && cur.expired(now) {
			delete(s.items, key)
		}
		s.mu.Unlock()
		return "", false, nil
	}
	return e.val, true, nil
}

// Set 写入键值与 TTL（ttl <= 0 表示不过期）。
func (s *Store) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	if s == nil {
		return nil
	}
	if s.mode == modeRedis {
		exp := ttl
		if exp < 0 {
			exp = 0
		}
		return s.rdb.Set(ctx, key, val, exp).Err()
	}
	now := time.Now()
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	s.mu.Lock()
	s.items[key] = memEntry{val: val, expiresAt: exp}
	s.sweepLocked(now)
	s.mu.Unlock()
	return nil
}

// Del 删除一个或多个键。
func (s *Store) Del(ctx context.Context, keys ...string) error {
	if s == nil || len(keys) == 0 {
		return nil
	}
	if s.mode == modeRedis {
		filtered := make([]string, 0, len(keys))
		for _, k := range keys {
			if k != "" {
				filtered = append(filtered, k)
			}
		}
		if len(filtered) == 0 {
			return nil
		}
		return s.rdb.Del(ctx, filtered...).Err()
	}
	s.mu.Lock()
	for _, k := range keys {
		delete(s.items, k)
	}
	s.mu.Unlock()
	return nil
}

// DelPrefix 按前缀批量清理键。Redis 使用 SCAN + DEL，禁止使用 KEYS。
func (s *Store) DelPrefix(ctx context.Context, prefix string) error {
	if s == nil {
		return nil
	}
	if s.mode == modeRedis {
		pattern := escapeRedisGlob(prefix) + "*"
		var cursor uint64
		for {
			keys, next, err := s.rdb.Scan(ctx, cursor, pattern, 200).Result()
			if err != nil {
				return err
			}
			if len(keys) > 0 {
				if err := s.rdb.Del(ctx, keys...).Err(); err != nil {
					return err
				}
			}
			cursor = next
			if cursor == 0 {
				return nil
			}
		}
	}
	s.mu.Lock()
	for k := range s.items {
		if strings.HasPrefix(k, prefix) {
			delete(s.items, k)
		}
	}
	s.mu.Unlock()
	return nil
}

// IncrWindow 固定窗口计数：首次递增（或键无过期时间）时设置窗口 TTL。
func (s *Store) IncrWindow(ctx context.Context, key string, window time.Duration) (int64, error) {
	if s == nil {
		return 1, nil
	}
	if s.mode == modeRedis {
		if window <= 0 {
			return s.rdb.Incr(ctx, key).Result()
		}
		ms := window.Milliseconds()
		if ms <= 0 {
			ms = 1
		}
		return incrWindowScript.Run(ctx, s.rdb, []string{key}, ms).Int64()
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[key]
	if !ok || e.expired(now) {
		var exp time.Time
		if window > 0 {
			exp = now.Add(window)
		}
		s.items[key] = memEntry{val: "1", expiresAt: exp}
		s.sweepLocked(now)
		return 1, nil
	}
	n, err := strconv.ParseInt(e.val, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("缓存计数键 %q 当前值不是合法整数: %w", key, err)
	}
	n++
	exp := e.expiresAt
	if exp.IsZero() && window > 0 {
		exp = now.Add(window)
	}
	s.items[key] = memEntry{val: strconv.FormatInt(n, 10), expiresAt: exp}
	return n, nil
}

// SetNX 仅在键不存在或已过期时写入，写入成功返回 true。
func (s *Store) SetNX(ctx context.Context, key, val string, ttl time.Duration) (bool, error) {
	if s == nil {
		return true, nil
	}
	if s.mode == modeRedis {
		exp := ttl
		if exp < 0 {
			exp = 0
		}
		return s.rdb.SetNX(ctx, key, val, exp).Result()
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.items[key]; ok && !e.expired(now) {
		return false, nil
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	s.items[key] = memEntry{val: val, expiresAt: exp}
	s.sweepLocked(now)
	return true, nil
}

// GetJSON 读取并反序列化 JSON 对象；未命中返回 (false, nil)。
func (s *Store) GetJSON(ctx context.Context, key string, dst any) (bool, error) {
	raw, ok, err := s.Get(ctx, key)
	if err != nil || !ok {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, fmt.Errorf("缓存键 %q JSON 反序列化失败: %w", key, err)
	}
	return true, nil
}

// SetJSON 序列化对象并写入缓存。
func (s *Store) SetJSON(ctx context.Context, key string, src any, ttl time.Duration) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("缓存键 %q JSON 序列化失败: %w", key, err)
	}
	return s.Set(ctx, key, string(b), ttl)
}

// Publish 向指定频道发布消息。
// Redis 模式使用 PUBLISH；内存模式向已订阅通道非阻塞投递复制后的 payload。
func (s *Store) Publish(ctx context.Context, channel string, payload []byte) error {
	if s == nil || channel == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.mode == modeRedis {
		if s.rdb == nil {
			return nil
		}
		return s.rdb.Publish(ctx, channel, payload).Err()
	}
	cp := make([]byte, len(payload))
	copy(cp, payload)
	s.mu.RLock()
	set := s.subs[channel]
	for ch := range set {
		select {
		case ch <- cp:
		default:
		}
	}
	s.mu.RUnlock()
	return nil
}

// Subscribe 订阅指定频道并阻塞消费消息，直到 ctx 取消后优雅退出。
// Redis 模式关闭底层 PubSub 连接；内存模式自动注销订阅通道防止泄漏。
func (s *Store) Subscribe(ctx context.Context, channel string, onMsg func([]byte)) error {
	if s == nil || channel == "" || onMsg == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.mode == modeRedis {
		if s.rdb == nil {
			return nil
		}
		ps := s.rdb.Subscribe(ctx, channel)
		defer func() { _ = ps.Close() }()
		ch := ps.Channel()
		for {
			select {
			case <-ctx.Done():
				return nil
			case msg, ok := <-ch:
				if !ok {
					return nil
				}
				if msg != nil {
					onMsg([]byte(msg.Payload))
				}
			}
		}
	}
	ch := make(chan []byte, 32)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = make(map[string]map[chan []byte]struct{})
	}
	set := s.subs[channel]
	if set == nil {
		set = make(map[chan []byte]struct{})
		s.subs[channel] = set
	}
	set[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if cur := s.subs[channel]; cur != nil {
			delete(cur, ch)
			if len(cur) == 0 {
				delete(s.subs, channel)
			}
		}
		s.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case msg := <-ch:
			onMsg(msg)
		}
	}
}

func (s *Store) sweepLocked(now time.Time) {
	s.writes++
	if s.writes%memSweepInterval != 0 && len(s.items) < 4096 {
		return
	}
	for k, e := range s.items {
		if e.expired(now) {
			delete(s.items, k)
		}
	}
}

func escapeRedisGlob(prefix string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`*`, `\*`,
		`?`, `\?`,
		`[`, `\[`,
		`]`, `\]`,
	)
	return replacer.Replace(prefix)
}
