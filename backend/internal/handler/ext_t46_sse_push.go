package handler

// T46：业务端轻量 SSE 实时红线与消息推送中心
//
// 路由：GET /api/biz/work/stream（挂载 h.bizLoad() 与 bizMenuGuard("work")，不挂载 bizAudit()）。
// - 首帧立即推送 event: snapshot（含未读消息数、红线计数、前 3 条红线摘要与最新未读消息）。
// - 收到 bizNotify 广播后实时推送 event: alert，并附带最新快照；25s 发送注释心跳保持长连接。
// - 支持 ?once=1 参数用于探活与单测；客户端断开时自动注销订阅通道，无 goroutine/内存泄漏。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"swplatform/internal/cache"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT46SsePush(a) })
}

const (
	t46SseChanCap       = 32
	t46SsePubSubChannel = "sw:sse:events"
	t46SseWarnInterval  = 60 // 秒
)

var (
	// 单用户与全局最大 SSE 并发连接数（包级可变，便于单测覆写）
	t46MaxConnsPerUser = 5
	t46MaxConnsTotal   = 500

	// 队列满丢弃推送计数与节流日志时间戳（Unix 秒）
	t46SseDropped       atomic.Uint64
	t46SseDropLogLast   atomic.Int64
	t46SsePubErrLogLast atomic.Int64

	// Redis Pub/Sub 跨实例广播状态
	t46PubSubMu     sync.RWMutex
	t46PubSubStore  *cache.Store
	t46PubSubOrigin string
	t46PubSubCancel context.CancelFunc
)

type t46SseEvent map[string]any

type t46SseWireMsg struct {
	Origin  string         `json:"origin"`
	UserIDs []uint         `json:"userIDs"`
	Event   map[string]any `json:"event"`
}

type t46SseHubState struct {
	mu    sync.RWMutex
	subs  map[uint]map[chan t46SseEvent]struct{}
	total int
}

var t46SseHub = &t46SseHubState{
	subs: map[uint]map[chan t46SseEvent]struct{}{},
}

func t46NewOrigin() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("inst-%d", time.Now().UnixNano())
}

func t46LogDropThrottled(dropped uint64) {
	now := time.Now().Unix()
	last := t46SseDropLogLast.Load()
	if now-last < t46SseWarnInterval {
		return
	}
	if t46SseDropLogLast.CompareAndSwap(last, now) {
		log.Printf("[sse] 队列已满丢弃推送计数=%d", dropped)
	}
}

func t46LogPubErrThrottled(err error) {
	now := time.Now().Unix()
	last := t46SsePubErrLogLast.Load()
	if now-last < t46SseWarnInterval {
		return
	}
	if t46SsePubErrLogLast.CompareAndSwap(last, now) {
		log.Printf("[sse] 跨实例发布推送失败: %v", err)
	}
}

func (s *t46SseHubState) addLocked(userID uint) (chan t46SseEvent, func()) {
	ch := make(chan t46SseEvent, t46SseChanCap)
	set := s.subs[userID]
	if set == nil {
		set = map[chan t46SseEvent]struct{}{}
		s.subs[userID] = set
	}
	set[ch] = struct{}{}
	s.total++
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			if cur := s.subs[userID]; cur != nil {
				if _, ok := cur[ch]; ok {
					delete(cur, ch)
					s.total--
					if s.total < 0 {
						s.total = 0
					}
				}
				if len(cur) == 0 {
					delete(s.subs, userID)
				}
			}
			s.mu.Unlock()
		})
	}
}

func (s *t46SseHubState) subscribe(userID uint) (chan t46SseEvent, func()) {
	s.mu.Lock()
	ch, unsub := s.addLocked(userID)
	s.mu.Unlock()
	return ch, unsub
}

func (s *t46SseHubState) trySubscribe(userID uint) (chan t46SseEvent, func(), bool) {
	s.mu.Lock()
	if (t46MaxConnsPerUser > 0 && len(s.subs[userID]) >= t46MaxConnsPerUser) ||
		(t46MaxConnsTotal > 0 && s.total >= t46MaxConnsTotal) {
		s.mu.Unlock()
		return nil, nil, false
	}
	ch, unsub := s.addLocked(userID)
	s.mu.Unlock()
	return ch, unsub, true
}

func (s *t46SseHubState) count(userID uint) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subs[userID])
}

func t46DeliverLocal(userIDs []uint, event map[string]any) {
	if len(userIDs) == 0 || event == nil {
		return
	}
	ev := t46SseEvent{}
	for k, v := range event {
		ev[k] = v
	}
	if _, ok := ev["ts"]; !ok {
		ev["ts"] = time.Now().Format(time.RFC3339)
	}
	t46SseHub.mu.RLock()
	defer t46SseHub.mu.RUnlock()
	seen := map[uint]bool{}
	for _, uid := range userIDs {
		if uid == 0 || seen[uid] {
			continue
		}
		seen[uid] = true
		for ch := range t46SseHub.subs[uid] {
			select {
			case ch <- ev:
			default:
				dropped := t46SseDropped.Add(1)
				t46LogDropThrottled(dropped)
			}
		}
	}
}

func t46HandlePubSubMessage(raw []byte) {
	if len(raw) == 0 {
		return
	}
	var msg t46SseWireMsg
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	t46PubSubMu.RLock()
	origin := t46PubSubOrigin
	t46PubSubMu.RUnlock()
	if msg.Origin == "" || msg.Origin == origin {
		return
	}
	t46DeliverLocal(msg.UserIDs, msg.Event)
}

func t46InitPubSub(store *cache.Store) {
	t46PubSubMu.Lock()
	if store == nil {
		if t46PubSubCancel != nil {
			t46PubSubCancel()
			t46PubSubCancel = nil
		}
		t46PubSubStore = nil
		t46PubSubMu.Unlock()
		return
	}
	if t46PubSubOrigin == "" {
		t46PubSubOrigin = t46NewOrigin()
	}
	if t46PubSubStore == store {
		t46PubSubMu.Unlock()
		return
	}
	if t46PubSubCancel != nil {
		t46PubSubCancel()
		t46PubSubCancel = nil
	}
	t46PubSubStore = store
	if store.Mode() != "redis" {
		t46PubSubMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t46PubSubCancel = cancel
	t46PubSubMu.Unlock()

	RegisterShutdown(cancel)
	go func() {
		if err := store.Subscribe(ctx, t46SsePubSubChannel, t46HandlePubSubMessage); err != nil {
			log.Printf("[sse] 订阅跨实例推送频道失败: %v", err)
		}
	}()
}

func t46SsePublish(userIDs []uint, event map[string]any) {
	if len(userIDs) == 0 || event == nil {
		return
	}
	ev := make(map[string]any, len(event)+1)
	for k, v := range event {
		ev[k] = v
	}
	if _, ok := ev["ts"]; !ok {
		ev["ts"] = time.Now().Format(time.RFC3339)
	}
	// 先立即投递本机订阅者
	t46DeliverLocal(userIDs, ev)

	// Redis 模式下再跨实例广播，失败不影响本机直投
	t46PubSubMu.RLock()
	store := t46PubSubStore
	origin := t46PubSubOrigin
	t46PubSubMu.RUnlock()
	if store == nil || store.Mode() != "redis" {
		return
	}
	raw, err := json.Marshal(t46SseWireMsg{
		Origin:  origin,
		UserIDs: userIDs,
		Event:   ev,
	})
	if err != nil {
		t46LogPubErrThrottled(err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := store.Publish(ctx, t46SsePubSubChannel, raw); err != nil {
		t46LogPubErrThrottled(err)
	}
}

func (h *H) registerT46SsePush(a *gin.RouterGroup) {
	t46InitPubSub(h.cacheStore())
	g := a.Group("/biz/work", h.bizLoad(), bizMenuGuard("work"))
	g.GET("/stream", h.t46SseStream)
}

type t46SseRedlineBrief struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Module    string `json:"module"`
	PlantName string `json:"plantName"`
	Link      string `json:"link"`
	Severity  string `json:"severity"`
}

func (h *H) t46SseBuildSnapshot(b *bizCtx, sc *mw.Scope) map[string]any {
	var unread int64
	var latestMsg any
	if h != nil && h.DB != nil && b != nil && h.DB.Migrator().HasTable(&BizMessage{}) {
		h.DB.Model(&BizMessage{}).Where("user_id = ? AND read_at IS NULL", b.User.ID).Count(&unread)
		var msg BizMessage
		if h.DB.Where("user_id = ? AND read_at IS NULL", b.User.ID).Order("id desc").Limit(1).Find(&msg).Error == nil && msg.ID > 0 {
			latestMsg = gin.H{
				"id":        msg.ID,
				"title":     msg.Title,
				"sender":    msg.Sender,
				"link":      msg.Link,
				"kind":      msg.Kind,
				"createdAt": msg.CreatedAt,
			}
		}
	}

	names := map[uint]string{}
	if h != nil && h.DB != nil && sc != nil && len(sc.PlantIDs) > 0 && h.DB.Migrator().HasTable(&model.Plant{}) {
		names = h.plantNames(sc.PlantIDs)
	}

	redlines := make([]t46SseRedlineBrief, 0, 3)
	redlineCount := 0
	if h != nil && h.DB != nil && b != nil && sc != nil {
		rich, _ := h.t44HubCollectRich(sc, b.menus, names, time.Now(), false)
		type ranked struct {
			item t46SseRedlineBrief
			crit bool
			tm   time.Time
		}
		all := make([]ranked, 0, 8)
		for _, it := range rich {
			if !it.IsRedline {
				continue
			}
			sev := "high"
			crit := false
			if it.Overdue || it.Kind == "eam_special_lock" || it.Kind == "data_quality_lock" || it.Kind == "hydro_mountain" || it.Kind == "t45_fence_sos" {
				sev = "critical"
				crit = true
			}
			all = append(all, ranked{
				item: t46SseRedlineBrief{
					Kind:      it.Kind,
					Title:     it.Title,
					Module:    it.Module,
					PlantName: it.PlantName,
					Link:      it.Link,
					Severity:  sev,
				},
				crit: crit,
				tm:   it.Time,
			})
		}
		sort.SliceStable(all, func(i, j int) bool {
			if all[i].crit != all[j].crit {
				return all[i].crit
			}
			return all[i].tm.After(all[j].tm)
		})
		redlineCount = len(all)
		for i := 0; i < len(all) && i < 3; i++ {
			redlines = append(redlines, all[i].item)
		}
	}

	return map[string]any{
		"unread":       unread,
		"redlineCount": redlineCount,
		"topRedlines":  redlines,
		"latestMsg":    latestMsg,
		"ts":           time.Now().Format(time.RFC3339),
	}
}

func t46SseWriteEvent(w gin.ResponseWriter, eventName string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
		return err
	}
	w.Flush()
	return nil
}

func (h *H) t46SseStream(c *gin.Context) {
	b := bizGet(c)
	sc := mw.Get(c)
	if b == nil || sc == nil {
		c.Status(http.StatusUnauthorized)
		return
	}

	// 建连前原子校验单用户与全局并发上限，超限直接返回 HTTP 429
	ch, unsub, ok := t46SseHub.trySubscribe(b.User.ID)
	if !ok {
		resp.Fail(c, http.StatusTooManyRequests, "实时推送连接数已达上限，请关闭多余标签页")
		return
	}
	defer unsub()

	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	hdr := c.Writer.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache, no-transform")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	if err := t46SseWriteEvent(c.Writer, "snapshot", h.t46SseBuildSnapshot(b, sc)); err != nil {
		return
	}
	if c.Query("once") == "1" {
		return
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			snap := h.t46SseBuildSnapshot(b, sc)
			snap["event"] = ev
			if err := t46SseWriteEvent(c.Writer, "alert", snap); err != nil {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
