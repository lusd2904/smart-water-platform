package microbus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ServiceEndpoint 描述域服务的完整只读接口地址，名称必须唯一。
type ServiceEndpoint struct {
	Name string
	URL  string
}

// TodoResult 只包含实际读取成功的域响应，失败域明确列入降级清单。
type TodoResult struct {
	Items            map[string]json.RawMessage `json:"items"`
	DegradedServices []string                   `json:"degradedServices"`
}

// TodoAggregator 供 auth-work 并行汇总各业务域待办。
type TodoAggregator struct {
	Client    *InternalClient
	Endpoints []ServiceEndpoint
}

// Aggregate 使用最多八个并行请求，单域超时不会阻断其他域。
func (a *TodoAggregator) Aggregate(ctx context.Context, plantID uint) TodoResult {
	result := TodoResult{Items: make(map[string]json.RawMessage), DegradedServices: make([]string, 0)}
	if a == nil {
		return result
	}
	for _, answer := range fetchDomains(ctx, a.Client, a.Endpoints, "plantId", strconv.FormatUint(uint64(plantID), 10)) {
		if answer.err != nil {
			result.DegradedServices = append(result.DegradedServices, answer.name)
			continue
		}
		result.Items[answer.name] = answer.raw
	}
	sort.Strings(result.DegradedServices)
	return result
}

// SpecialLockChecker 供 eam-scm 向锁票唯一真相源发起只读预检。
type SpecialLockChecker struct {
	Client   *InternalClient
	Endpoint string
	Service  string
}

// SpecialLockResult 明确区分业务锁定与远端不可用。
type SpecialLockResult struct {
	Allowed          bool     `json:"allowed"`
	Reason           string   `json:"reason"`
	DegradedServices []string `json:"degradedServices"`
}

// Check 缺密钥、状态不明、目标厂站不符与远端不可达时全部关闭放行。
func (s *SpecialLockChecker) Check(ctx context.Context, plantID uint) SpecialLockResult {
	service := "eam-scm"
	if s != nil && s.Service != "" {
		service = s.Service
	}
	deny := func(reason string) SpecialLockResult {
		return SpecialLockResult{Reason: reason, DegradedServices: []string{service}}
	}
	if s == nil || !s.Client.Configured() {
		return deny("内部调用密钥未配置，已按安全策略拦截")
	}
	if s.Endpoint == "" || plantID == 0 {
		return deny("锁票服务地址或厂站参数无效，已拦截")
	}
	body, _ := json.Marshal(struct {
		PlantID uint `json:"plantId"`
	}{plantID})
	raw, err := s.Client.Call(ctx, service, http.MethodPost, s.Endpoint, body)
	if err != nil {
		return deny("锁票服务不可达或请求失败，已拦截")
	}
	raw, err = domainPayload(raw)
	if err != nil {
		return deny("锁票服务响应无效，已拦截")
	}
	var remote struct {
		PlantID   uint   `json:"plantId"`
		Available *bool  `json:"available"`
		Locked    *bool  `json:"locked"`
		Reason    string `json:"reason"`
	}
	if json.Unmarshal(raw, &remote) != nil || remote.PlantID != plantID || remote.Available == nil || !*remote.Available || remote.Locked == nil {
		return deny("锁票状态无法确认，已按安全策略拦截")
	}
	reason := strings.TrimSpace(remote.Reason)
	if *remote.Locked {
		if reason == "" {
			reason = "存在有效特种设备锁票，禁止继续办理"
		}
		return SpecialLockResult{Reason: reason, DegradedServices: []string{}}
	}
	return SpecialLockResult{Allowed: true, Reason: "未发现有效特种设备锁票", DegradedServices: []string{}}
}

// EvidenceSource 是带来源名称的规范化履约证据。
type EvidenceSource struct {
	Source string          `json:"source"`
	Data   json.RawMessage `json:"data"`
}

// EvidenceResult 的摘要同时绑定合同、证据和降级域清单；完整性单独标明。
// 摘要可检测正文变化，调用方必须将摘要保存到可信存储以校验证据。
type EvidenceResult struct {
	ContractID       string           `json:"contractId"`
	Evidence         []EvidenceSource `json:"evidence"`
	SHA256           string           `json:"sha256"`
	Complete         bool             `json:"complete"`
	DegradedServices []string         `json:"degradedServices"`
}

// ContractEvidencePuller 供 finance-proj 只读拉取多域履约证据。
type ContractEvidencePuller struct {
	Client    *InternalClient
	Endpoints []ServiceEndpoint
}

// Pull 按来源排序，规范化对象键序并保持数字精度后计算确定性 SHA-256。
func (p *ContractEvidencePuller) Pull(ctx context.Context, contractID string) (EvidenceResult, error) {
	result := EvidenceResult{ContractID: contractID, Evidence: make([]EvidenceSource, 0), DegradedServices: make([]string, 0)}
	if p == nil || !p.Client.Configured() {
		return result, errors.New("内部调用密钥未配置")
	}
	if strings.TrimSpace(contractID) == "" {
		return result, errors.New("合同编号不能为空")
	}
	if len(p.Endpoints) == 0 {
		return result, errors.New("未配置履约证据来源")
	}
	for _, answer := range fetchDomains(ctx, p.Client, p.Endpoints, "contractId", contractID) {
		if answer.err != nil {
			result.DegradedServices = append(result.DegradedServices, answer.name)
			continue
		}
		result.Evidence = append(result.Evidence, EvidenceSource{Source: answer.name, Data: answer.raw})
	}
	sort.Slice(result.Evidence, func(i, j int) bool { return result.Evidence[i].Source < result.Evidence[j].Source })
	sort.Strings(result.DegradedServices)
	if len(result.Evidence) == 0 {
		return result, errors.New("所有履约证据来源均不可用")
	}
	result.Complete = len(result.DegradedServices) == 0
	canonical, err := json.Marshal(struct {
		ContractID       string           `json:"contractId"`
		Evidence         []EvidenceSource `json:"evidence"`
		DegradedServices []string         `json:"degradedServices"`
	}{result.ContractID, result.Evidence, result.DegradedServices})
	if err != nil {
		return result, fmt.Errorf("履约证据编码失败: %w", err)
	}
	digest := sha256.Sum256(canonical)
	result.SHA256 = hex.EncodeToString(digest[:])
	return result, nil
}

type domainAnswer struct {
	name string
	raw  json.RawMessage
	err  error
}

func fetchDomains(ctx context.Context, client *InternalClient, endpoints []ServiceEndpoint, key, value string) []domainAnswer {
	answers := make([]domainAnswer, len(endpoints))
	counts := make(map[string]int)
	for _, endpoint := range endpoints {
		counts[endpoint.Name]++
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	workers := len(endpoints)
	if workers > 8 {
		workers = 8
	}
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				endpoint := endpoints[index]
				answer := domainAnswer{name: endpoint.Name}
				if strings.TrimSpace(endpoint.Name) == "" || counts[endpoint.Name] != 1 {
					answer.err = errors.New("域服务名称为空或重复")
					answers[index] = answer
					continue
				}
				target, err := url.Parse(endpoint.URL)
				if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
					answer.err = errors.New("域服务地址无效")
					answers[index] = answer
					continue
				}
				query := target.Query()
				query.Set(key, value)
				target.RawQuery = query.Encode()
				raw, err := client.Call(ctx, endpoint.Name, http.MethodGet, target.String(), nil)
				if err == nil {
					answer.raw, err = domainPayload(raw)
				}
				answer.err = err
				answers[index] = answer
			}
		}()
	}
	for index := range endpoints {
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	return answers
}

// domainPayload 兼容统一响应信封及直接 JSON 正文，拒绝业务错误与空证据。
func domainPayload(raw []byte) (json.RawMessage, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, errors.New("域服务响应不是有效 JSON")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("域服务响应包含多余内容")
	}
	if object, ok := value.(map[string]any); ok {
		if code, exists := object["code"]; exists {
			if code != json.Number("0") {
				return nil, errors.New("域服务返回业务错误")
			}
			value = object["data"]
		}
	}
	if value == nil {
		return nil, errors.New("域服务未返回有效正文")
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("域服务响应规范化失败")
	}
	return canonical, nil
}
