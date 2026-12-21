package microbus

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testEvent(id string) Event {
	return Event{EventID: id, Topic: TopicWorkTodoChanged, SourceService: "auth-work", PlantID: 7, Payload: json.RawMessage(`{"changed":true}`), OccurredAt: time.Now().UTC()}
}

func TestEventBusMemorySubscribeAndDeduplicate(t *testing.T) {
	bus := NewEventBus(nil, "auth-work")
	var calls atomic.Int32
	cancel := bus.Subscribe(TopicWorkTodoChanged, func(Event) { calls.Add(1) })
	if err := bus.Publish(context.Background(), testEvent("event-1")); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(context.Background(), testEvent("event-1")); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("订阅调用次数=%d，期望 1", calls.Load())
	}
	cancel()
	if err := bus.Publish(context.Background(), testEvent("event-2")); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("取消订阅后调用次数=%d", calls.Load())
	}
}

func TestEventBusPanicIsolationAndBound(t *testing.T) {
	bus := NewEventBus(nil, "auth-work")
	bus.SetCapacity(2)
	var calls atomic.Int32
	bus.Subscribe(TopicAlarmRaised, func(Event) { panic("订阅回调异常") })
	bus.Subscribe(TopicAlarmRaised, func(Event) { calls.Add(1) })
	for i := 0; i < 4; i++ {
		event := testEvent(string(rune('a' + i)))
		event.Topic = TopicAlarmRaised
		if err := bus.Publish(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("异常订阅隔离失败，成功订阅调用=%d", calls.Load())
	}
	if len(bus.seen) != 2 {
		t.Fatalf("幂等记录数量=%d，期望 2", len(bus.seen))
	}
}

func TestInternalRequestSignatureReplayAndTamper(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://internal/api/check?plantId=7", nil)
	body := []byte("原始内容")
	if err := SignRequest(req, body, "内部密钥"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyRequest(req, body, "内部密钥"); err != nil {
		t.Fatalf("有效签名未通过：%v", err)
	}
	if VerifyRequest(req, body, "内部密钥") == nil {
		t.Fatal("重复请求未被拒绝")
	}
	changed, _ := http.NewRequest(http.MethodPost, "http://internal/api/check?plantId=7", nil)
	if err := SignRequest(changed, body, "内部密钥"); err != nil {
		t.Fatal(err)
	}
	if VerifyRequest(changed, []byte("篡改内容"), "内部密钥") == nil {
		t.Fatal("篡改内容未被拒绝")
	}
	stale, _ := http.NewRequest(http.MethodGet, "http://internal/api/check", nil)
	stale.Header.Set(InternalTsHeader, strconv.FormatInt(time.Now().Add(-61*time.Second).Unix(), 10))
	stale.Header.Set(InternalNonceHeader, "00112233445566778899aabbccddeeff")
	stale.Header.Set(InternalSignHeader, strings.Repeat("0", 64))
	if VerifyRequest(stale, nil, "内部密钥") == nil {
		t.Fatal("过期请求未被拒绝")
	}
}

func TestInternalClientCircuitBreakerAndTodoPartialFailure(t *testing.T) {
	var goodCalls atomic.Int32
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { goodCalls.Add(1); _, _ = w.Write([]byte(`{"count":2}`)) }))
	defer good.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "暂不可用", http.StatusServiceUnavailable)
	}))
	defer bad.Close()
	client := NewInternalClient(time.Second)
	client.Token = "内部密钥"
	client.FailureLimit = 2
	client.OpenFor = time.Minute
	for i := 0; i < 2; i++ {
		_, _ = client.Call(context.Background(), "offline", http.MethodGet, bad.URL, nil)
	}
	if !reflect.DeepEqual(client.DegradedServices(), []string{"offline"}) {
		t.Fatalf("熔断降级服务=%v", client.DegradedServices())
	}
	agg := TodoAggregator{Client: client, Endpoints: []ServiceEndpoint{{Name: "online", URL: good.URL}, {Name: "offline", URL: bad.URL}}}
	result := agg.Aggregate(context.Background(), 7)
	if _, ok := result.Items["online"]; !ok {
		t.Fatalf("未汇总在线服务结果：%+v", result)
	}
	if !reflect.DeepEqual(result.DegradedServices, []string{"offline"}) {
		t.Fatalf("局部降级清单=%v", result.DegradedServices)
	}
	if goodCalls.Load() != 1 {
		t.Fatalf("在线服务调用次数=%d", goodCalls.Load())
	}
}

func TestSpecialLockCheckerFailClosed(t *testing.T) {
	noKey := NewInternalClient(time.Second)
	noKey.Token = ""
	result := (&SpecialLockChecker{Client: noKey, Endpoint: "http://127.0.0.1:1"}).Check(context.Background(), 7)
	if result.Allowed || len(result.DegradedServices) != 1 {
		t.Fatalf("缺密钥应拦截：%+v", result)
	}
	client := NewInternalClient(time.Second)
	client.Token = "内部密钥"
	result = (&SpecialLockChecker{Client: client, Endpoint: "http://127.0.0.1:1"}).Check(context.Background(), 7)
	if result.Allowed || !strings.Contains(result.Reason, "拦截") {
		t.Fatalf("远端不可达应拦截：%+v", result)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"available":true,"locked":true,"plantId":7,"reason":"超期锁票"}}`))
	}))
	defer server.Close()
	locked := (&SpecialLockChecker{Client: client, Endpoint: server.URL}).Check(context.Background(), 7)
	if locked.Allowed || locked.Reason != "超期锁票" {
		t.Fatalf("有效锁票未拦截：%+v", locked)
	}
}

func TestContractEvidenceHashStable(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"z":1,"a":2}`)) }))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"id":"x"}`)) }))
	defer second.Close()
	client := NewInternalClient(time.Second)
	client.Token = "内部密钥"
	a := ContractEvidencePuller{Client: client, Endpoints: []ServiceEndpoint{{Name: "finance", URL: first.URL}, {Name: "proj", URL: second.URL}}}
	b := ContractEvidencePuller{Client: client, Endpoints: []ServiceEndpoint{{Name: "proj", URL: second.URL}, {Name: "finance", URL: first.URL}}}
	x, err := a.Pull(context.Background(), "合同-1")
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.Pull(context.Background(), "合同-1")
	if err != nil {
		t.Fatal(err)
	}
	if !x.Complete || x.SHA256 == "" || x.SHA256 != y.SHA256 {
		t.Fatalf("摘要不稳定或证据不完整：%+v 与 %+v", x, y)
	}
}
