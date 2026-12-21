// Package microbus 提供跨服务事件、内部调用与解耦组件。
package microbus

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"swplatform/internal/cache"
	"sync"
	"time"
)

const (
	TopicWorkTodoChanged       = "work.todo.changed"
	TopicEAMSpecialLockChanged = "eam.special_lock.changed"
	TopicContractEvidenceReady = "contract.evidence.ready"
	TopicAlarmRaised           = "alarm.raised"
	TopicDispatchIssued        = "dispatch.issued"
	DefaultEventCapacity       = 4096
)

// Event 是跨服务传递的事件信封，载荷在每次交付时独立复制。
type Event struct {
	EventID       string          `json:"eventId"`
	Topic         string          `json:"topic"`
	SourceService string          `json:"sourceService"`
	PlantID       uint            `json:"plantId"`
	Payload       json.RawMessage `json:"payload"`
	OccurredAt    time.Time       `json:"occurredAt"`
}

type seenEvent struct {
	id string
	at time.Time
}

// EventBus 在进程内分发事件，并可复用缓存层的 Redis 发布订阅。
// 幂等记录按接收顺序清理，最多保留容量上限且最长保留二十四小时。
type EventBus struct {
	mu       sync.Mutex
	seen     map[string]*list.Element
	order    *list.List
	capacity int
	subs     map[string]map[uint64]func(Event)
	nextID   uint64
	store    *cache.Store
	service  string
}

// NewEventBus 创建事件总线；未配置 Redis 时仅使用进程内分发。
func NewEventBus(store *cache.Store, sourceService string) *EventBus {
	return &EventBus{seen: make(map[string]*list.Element), order: list.New(), capacity: DefaultEventCapacity, subs: make(map[string]map[uint64]func(Event)), store: store, service: sourceService}
}

// SetCapacity 设置幂等记录上限，已有记录超限时立即清理最早记录。
func (b *EventBus) SetCapacity(n int) {
	if n < 1 {
		n = 1
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.capacity = n
	b.sweepLocked(time.Now())
}

// Subscribe 注册主题订阅者并返回可重复调用的取消订阅函数。
func (b *EventBus) Subscribe(topic string, fn func(Event)) func() {
	if b == nil || strings.TrimSpace(topic) == "" || fn == nil {
		return func() {}
	}
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[uint64]func(Event))
	}
	b.subs[topic][id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.subs[topic], id)
		if len(b.subs[topic]) == 0 {
			delete(b.subs, topic)
		}
	}
}

// Publish 校验信封、执行本地分发，并同步发布至已配置的 Redis。
// Redis 不可达时本地订阅者仍收到事件，错误如实交由调用方处理。
func (b *EventBus) Publish(ctx context.Context, event Event) error {
	if b == nil {
		return errors.New("事件总线未配置")
	}
	if event.SourceService == "" {
		event.SourceService = b.service
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if err := validateEvent(event); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("事件发布已取消: %w", err)
	}
	b.deliver(event)
	if b.store != nil && b.store.Mode() == "redis" {
		raw, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("事件编码失败: %w", err)
		}
		if err := b.store.Publish(ctx, "sw:event:"+event.Topic, raw); err != nil {
			return fmt.Errorf("事件已本地分发，远端发布失败: %w", err)
		}
	}
	return nil
}

// ListenRedis 阻塞消费指定远端主题直至上下文取消；收到的事件不会再次远端发布。
// 每个主题由调用方启动一次消费，缓存层负责断线重连与退出时释放连接。
func (b *EventBus) ListenRedis(ctx context.Context, topic string) error {
	if b == nil || b.store == nil || b.store.Mode() != "redis" {
		return nil
	}
	if strings.TrimSpace(topic) == "" {
		return errors.New("事件主题不能为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return b.store.Subscribe(ctx, "sw:event:"+topic, func(raw []byte) {
		var event Event
		if json.Unmarshal(raw, &event) != nil || event.Topic != topic || validateEvent(event) != nil {
			log.Printf("远端事件格式无效，主题=%s", topic)
			return
		}
		b.deliver(event)
	})
}

func validateEvent(event Event) error {
	if strings.TrimSpace(event.EventID) == "" || strings.TrimSpace(event.Topic) == "" || strings.TrimSpace(event.SourceService) == "" {
		return errors.New("事件编号、主题和来源服务不能为空")
	}
	if len(event.Payload) > 0 && !json.Valid(event.Payload) {
		return errors.New("事件载荷必须为有效的 JSON")
	}
	if event.OccurredAt.IsZero() {
		return errors.New("事件发生时间不能为空")
	}
	return nil
}

func (b *EventBus) deliver(event Event) bool {
	b.mu.Lock()
	now := time.Now()
	b.sweepLocked(now)
	if element, exists := b.seen[event.EventID]; exists {
		element.Value = seenEvent{id: event.EventID, at: now}
		b.order.MoveToBack(element)
		b.mu.Unlock()
		return false
	}
	b.seen[event.EventID] = b.order.PushBack(seenEvent{id: event.EventID, at: now})
	b.sweepLocked(now)
	callbacks := make([]func(Event), 0, len(b.subs[event.Topic]))
	for _, fn := range b.subs[event.Topic] {
		callbacks = append(callbacks, fn)
	}
	b.mu.Unlock()
	for _, fn := range callbacks {
		func() {
			defer func() {
				if value := recover(); value != nil {
					log.Printf("事件订阅者异常，主题=%s，事件=%s，原因=%v", event.Topic, event.EventID, value)
				}
			}()
			copied := event
			copied.Payload = append(json.RawMessage(nil), event.Payload...)
			fn(copied)
		}()
	}
	return true
}

func (b *EventBus) sweepLocked(now time.Time) {
	for first := b.order.Front(); first != nil; first = b.order.Front() {
		entry := first.Value.(seenEvent)
		if len(b.seen) <= b.capacity && now.Sub(entry.at) < 24*time.Hour {
			break
		}
		delete(b.seen, entry.id)
		b.order.Remove(first)
	}
}
