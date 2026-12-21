package openplatform

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/httputil"
)

var ErrDenied = errors.New("业务门禁未通过")

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未配置")
	}
	return db.AutoMigrate(&AssetRegister{}, &AssetCost{}, &DataProduct{}, &OpenConsumer{}, &OpenWebhook{}, &AIModel{}, &AIEdgeNode{}, &AIKGRelation{})
}

func ReviewAsset(db *gorm.DB, id uint) error {
	var a AssetRegister
	if err := db.First(&a, id).Error; err != nil {
		return err
	}
	if strings.TrimSpace(a.Source) == "" || strings.TrimSpace(a.OwnershipBasis) == "" || strings.TrimSpace(a.CostVoucher) == "" || !a.CostReviewed || !validClassification(a.Classification) || !a.SensitiveRiskReviewed {
		return ErrDenied
	}
	return db.Model(&a).Update("status", "registered").Error
}
func validClassification(v string) bool {
	return v == "一般数据" || v == "重要数据" || v == "核心数据"
}
func PublishProduct(db *gorm.DB, id uint) error {
	var p DataProduct
	if err := db.First(&p, id).Error; err != nil {
		return err
	}
	if p.AssetID == 0 || strings.TrimSpace(p.ContractNo) == "" || strings.TrimSpace(p.BillingMode) == "" || p.Quota <= 0 {
		return ErrDenied
	}
	var a AssetRegister
	if err := db.First(&a, p.AssetID).Error; err != nil {
		return err
	}
	if a.Status != "registered" {
		return ErrDenied
	}
	return db.Model(&p).Update("status", "published").Error
}
func NewCredential() (secret, hash, prefix string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return
	}
	secret = hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(secret))
	hash = hex.EncodeToString(sum[:])
	prefix = secret[:8]
	return
}
func HashSecret(v string) string { s := sha256.Sum256([]byte(v)); return hex.EncodeToString(s[:]) }
func VerifySignature(secret, body, signature string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	got, err := hex.DecodeString(strings.TrimSpace(signature))
	return err == nil && hmac.Equal(got, mac.Sum(nil))
}

func ValidateWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return ErrDenied
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return ErrDenied
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return ErrDenied
		}
		return nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return ErrDenied
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return ErrDenied
		}
	}
	return nil
}
func ApproveModel(db *gorm.DB, id uint, benchmarkMin, safetyMin float64) error {
	var m AIModel
	if err := db.First(&m, id).Error; err != nil {
		return err
	}
	if m.BenchmarkScore < benchmarkMin || m.SafetyScore < safetyMin {
		return ErrDenied
	}
	m.PreviousVersion = m.Version
	m.Status = "approved"
	return db.Save(&m).Error
}
func SetModelTraffic(db *gorm.DB, id uint, pct int) error {
	if pct < 0 || pct > 100 {
		return ErrDenied
	}
	r := db.Model(&AIModel{}).Where("id = ? AND status = ?", id, "approved").Update("traffic_percent", pct)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return ErrDenied
	}
	return nil
}
func RollbackModel(db *gorm.DB, id uint) error {
	var m AIModel
	if err := db.First(&m, id).Error; err != nil {
		return err
	}
	if m.PreviousVersion == "" {
		return ErrDenied
	}
	m.Version, m.PreviousVersion = m.PreviousVersion, m.Version
	m.TrafficPercent = 0
	return db.Save(&m).Error
}
func PrecheckEdge(n AIEdgeNode) error {
	if len(n.ExpectedHash) != 64 || n.AlgorithmHash != n.ExpectedHash {
		return ErrDenied
	}
	return nil
}
func NodeOnline(n AIEdgeNode, now time.Time) bool {
	return !n.HeartbeatAt.IsZero() && now.Sub(n.HeartbeatAt) <= 2*time.Minute && now.After(n.HeartbeatAt)
}
func KGPath(rows []AIKGRelation, start, target string, plantIDs []uint) ([]string, error) {
	if len(plantIDs) == 0 {
		return nil, ErrDenied
	}
	graph := map[string][]string{}
	for _, e := range rows {
		if !httputil.ContainsPlant(plantIDs, e.PlantID) {
			continue
		}
		if e.CriticalAction && !e.HumanSigned {
			continue
		}
		graph[e.FromNode] = append(graph[e.FromNode], e.ToNode)
	}
	queue := [][]string{{start}}
	seen := map[string]bool{start: true}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		last := path[len(path)-1]
		if last == target {
			return path, nil
		}
		for _, next := range graph[last] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, append(append([]string(nil), path...), next))
			}
		}
	}
	return nil, fmt.Errorf("未找到已授权关联路径")
}
