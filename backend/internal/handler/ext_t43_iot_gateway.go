package handler

// ============================================================================
// T43-01：IoT 多协议网关解码、告警风暴两级抑制与持续离线自动派单闭环
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t43-iot/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，严禁使用 DELETE / PATCH；
//   - 文件内所有非导出函数、变量、常量与结构体均以 t43Iot 开头（registerT43IotGateway 除外）；
//   - 导出 4 张 GORM 模型与 PolishT43IotDemoData(db *gorm.DB) error，兼容 MySQL 8.0 与 SQLite。
// ============================================================================

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT43IotGateway(a) })
}

// ---------------------------------------------------------------- 常量与错误

const (
	t43IotProtoSL651  = "SL651-2014"
	t43IotProtoSZY206 = "SZY206"
	t43IotProtoModbus = "Modbus-TCP"
	t43IotProtoHJ212  = "HJ212-2017"

	t43IotMaxMaintWindowDur = 72 * time.Hour
	t43IotDefaultScanHours  = 4.0
)

var (
	t43IotSeq uint32

	t43IotAllowedProtos = map[string]bool{
		t43IotProtoSL651:  true,
		t43IotProtoSZY206: true,
		t43IotProtoModbus: true,
		t43IotProtoHJ212:  true,
	}

	t43IotAllowedStatuses = map[string]bool{
		"online":   true,
		"offline":  true,
		"degraded": true,
	}

	t43IotAllowedMaintTypes = map[string]bool{
		"洗池冲洗": true,
		"仪表校准": true,
		"设备大修": true,
		"停电检修": true,
	}

	t43IotErrAlreadyDispatched = errors.New("该离线任务已派发工单或已恢复，不可重复派单")
)

// ---------------------------------------------------------------- GORM 模型（兼容 MySQL 8.0 与 SQLite）

// T43IotGateway IoT 多协议网关设备台账
type T43IotGateway struct {
	model.Base
	GatewayCode       string     `gorm:"size:48;uniqueIndex" json:"gatewayCode"`
	PlantID           uint       `gorm:"index" json:"plantId"`
	Name              string     `gorm:"size:128" json:"name"`
	Protocol          string     `gorm:"size:24;index" json:"protocol"` // SL651-2014|SZY206|Modbus-TCP|HJ212-2017
	EndpointAddr      string     `gorm:"size:128" json:"endpointAddr"`
	StationCode       string     `gorm:"size:64" json:"stationCode"`
	HeartbeatSec      int        `json:"heartbeatSec"`
	SubDeviceCount    int        `json:"subDeviceCount"`
	OnlineStatus      string     `gorm:"size:16;index" json:"onlineStatus"` // online|offline|degraded
	LastPacketAt      *time.Time `json:"lastPacketAt"`
	CrcErrorCount     int        `json:"crcErrorCount"`
	LastDecodeSummary string     `gorm:"size:512" json:"lastDecodeSummary"`
	PlantName         string     `gorm:"-" json:"plantName,omitempty"`
	SampleFrame       string     `gorm:"-" json:"sampleFrame,omitempty"`
}

func (T43IotGateway) TableName() string { return "t43_iot_gateways" }

// T43IotMaintWindow 维护屏蔽窗口（最严不超过 72 小时）
type T43IotMaintWindow struct {
	model.Base
	WindowCode  string    `gorm:"size:48;uniqueIndex" json:"windowCode"`
	PlantID     uint      `gorm:"index" json:"plantId"`
	GatewayID   uint      `gorm:"index" json:"gatewayId"`
	DeviceCode  string    `gorm:"size:64;index" json:"deviceCode"`
	WindowType  string    `gorm:"size:32" json:"windowType"` // 洗池冲洗|仪表校准|设备大修|停电检修
	StartAt     time.Time `gorm:"index" json:"startAt"`
	EndAt       time.Time `gorm:"index" json:"endAt"`
	Status      string    `gorm:"size:16;index" json:"status"` // active|cancelled|expired
	Reason      string    `gorm:"size:255" json:"reason"`
	CreatedBy   string    `gorm:"size:64" json:"createdBy"`
	PlantName   string    `gorm:"-" json:"plantName,omitempty"`
	GatewayName string    `gorm:"-" json:"gatewayName,omitempty"`
}

func (T43IotMaintWindow) TableName() string { return "t43_iot_maint_windows" }

// T43IotStormEvent 告警风暴两级抑制与归并流水
type T43IotStormEvent struct {
	model.Base
	EventCode       string    `gorm:"size:48;uniqueIndex" json:"eventCode"`
	PlantID         uint      `gorm:"index" json:"plantId"`
	GatewayID       uint      `gorm:"index" json:"gatewayId"`
	GatewayName     string    `gorm:"size:128" json:"gatewayName"`
	Action          string    `gorm:"size:24;index" json:"action"` // masked_maint|suppressed_storm|passed
	RawCount        int       `json:"rawCount"`
	EmittedCount    int       `json:"emittedCount"`
	SuppressedCount int       `json:"suppressedCount"`
	RootAlarmID     uint      `gorm:"index" json:"rootAlarmId"`
	Summary         string    `gorm:"size:512" json:"summary"`
	DetailJson      string    `gorm:"type:text" json:"detailJson"`
	OccurredAt      time.Time `gorm:"index" json:"occurredAt"`
	PlantName       string    `gorm:"-" json:"plantName,omitempty"`
}

func (T43IotStormEvent) TableName() string { return "t43_iot_storm_events" }

// T43IotOfflineTask 持续离线设备扫描与自动派单闭环任务
type T43IotOfflineTask struct {
	model.Base
	TaskCode      string     `gorm:"size:48;uniqueIndex" json:"taskCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	GatewayID     uint       `gorm:"index" json:"gatewayId"`
	IotCode       string     `gorm:"size:40;index" json:"iotCode"`
	DeviceName    string     `gorm:"size:128" json:"deviceName"`
	TargetType    string     `gorm:"size:32" json:"targetType"`
	OfflineHours  float64    `json:"offlineHours"`
	LastSeenAt    *time.Time `json:"lastSeenAt"`
	Status        string     `gorm:"size:16;index" json:"status"` // open|dispatched|recovered
	WorkOrderID   uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode string     `gorm:"size:32" json:"workOrderCode"`
	Note          string     `gorm:"size:255" json:"note"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

func (T43IotOfflineTask) TableName() string { return "t43_iot_offline_tasks" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT43IotGateway(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T43IotGateway{},
			&T43IotMaintWindow{},
			&T43IotStormEvent{},
			&T43IotOfflineTask{},
		); err != nil {
			fmt.Println("t43-iot automigrate:", err)
		}
	}
	if a == nil {
		return
	}
	g := a.Group("/biz/t43-iot", h.bizAudit(), h.bizLoad(), bizMenuGuard("iot"))
	needEdit := bizNeed("iot.bind.edit")
	bizR(g, http.MethodGet, "/overview", "IoT网关与风暴抑制总览", h.t43IotOverview)
	bizR(g, http.MethodGet, "/gateways", "IoT多协议网关列表", h.t43IotGatewayList)
	bizR(g, http.MethodPost, "/gateways", "新建IoT多协议网关", needEdit, h.t43IotGatewayCreate)
	bizR(g, http.MethodPut, "/gateways/:id", "更新IoT多协议网关", needEdit, h.t43IotGatewayUpdate)
	bizR(g, http.MethodPost, "/gateways/:id/decode", "协议报文真解码校验", needEdit, h.t43IotGatewayDecode)
	bizR(g, http.MethodGet, "/maint-windows", "维护屏蔽窗口列表", h.t43IotMaintList)
	bizR(g, http.MethodPost, "/maint-windows", "创建维护屏蔽窗口", needEdit, h.t43IotMaintCreate)
	bizR(g, http.MethodPut, "/maint-windows/:id", "修改维护屏蔽窗口", needEdit, h.t43IotMaintUpdate)
	bizR(g, http.MethodPost, "/maint-windows/:id/cancel", "取消维护屏蔽窗口", needEdit, h.t43IotMaintCancel)
	bizR(g, http.MethodGet, "/storm/events", "告警风暴抑制流水列表", h.t43IotStormEvents)
	bizR(g, http.MethodPost, "/storm/ingest", "告警风暴抑制引擎接入", needEdit, h.t43IotStormIngest)
	bizR(g, http.MethodGet, "/offline/tasks", "持续离线设备任务列表", h.t43IotOfflineList)
	bizR(g, http.MethodPost, "/offline/scan", "扫描持续离线设备", needEdit, h.t43IotOfflineScan)
	bizR(g, http.MethodPost, "/offline/:id/to-wo", "离线设备自动派发维修工单", needEdit, h.t43IotOfflineToWO)
	bizR(g, http.MethodPost, "/calibrate", "初始化IoT网关与抑制演示数据", needEdit, h.t43IotCalibrate)
}

// ---------------------------------------------------------------- 基础辅助函数

func t43IotIDParam(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "参数 ID 无效")
		return 0, false
	}
	return uint(v), true
}

func t43IotNextCode(prefix string) string {
	n := atomic.AddUint32(&t43IotSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t43IotTrunc(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t43IotRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t43IotActorName(b *bizCtx) string {
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "系统值守"
}

func t43IotPlantOrgPath(tx *gorm.DB, pid uint) string {
	var o model.Org
	tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).Limit(1).Find(&o)
	return o.Path
}

func t43IotScopePlants(c *gin.Context, rawPlantID string) ([]uint, bool) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		return nil, true
	}
	if strings.TrimSpace(rawPlantID) == "" {
		return sc.PlantIDs, true
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(rawPlantID), 10, 32)
	if err != nil || pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站 ID 参数无效")
		return nil, false
	}
	if !bizHasPlant(sc, uint(pid)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站数据")
		return nil, false
	}
	return []uint{uint(pid)}, true
}

func t43IotParseTime(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, errors.New("时间不能为空")
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	layouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("时间格式无效：%s（请使用 ISO8601 或 YYYY-MM-DD HH:MM）", s)
}

func t43IotFormatHex(data []byte) string {
	parts := make([]string, len(data))
	for i, b := range data {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, " ")
}

func t43IotParseHexFrame(raw string) ([]byte, error) {
	cleaned := strings.NewReplacer(" ", "", "\t", "", "\r", "", "\n", "", "-", "", ":", "").Replace(strings.TrimSpace(raw))
	if cleaned == "" || len(cleaned)%2 != 0 {
		return nil, errors.New("十六进制报文长度非法，必须为偶数个十六进制字符")
	}
	out, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("十六进制报文包含非法字符：%v", err)
	}
	return out, nil
}

func t43IotDecodeBCD(data []byte) (string, error) {
	var sb strings.Builder
	sb.Grow(len(data) * 2)
	for _, b := range data {
		hi := (b >> 4) & 0x0F
		lo := b & 0x0F
		if hi > 9 || lo > 9 {
			return "", fmt.Errorf("BCD 编码非法：0x%02X", b)
		}
		sb.WriteByte('0' + hi)
		sb.WriteByte('0' + lo)
	}
	return sb.String(), nil
}

func t43IotDecodeBCDFloat(data []byte, decimals int) (float64, error) {
	if len(data) == 0 {
		return 0, errors.New("BCD 数值字节为空")
	}
	negative := false
	buf := append([]byte(nil), data...)
	if (buf[0]>>4)&0x0F == 0x0F {
		negative = true
		buf[0] = buf[0] & 0x0F
	}
	digits, err := t43IotDecodeBCD(buf)
	if err != nil {
		return 0, err
	}
	val, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		return 0, err
	}
	if decimals > 0 {
		val /= math.Pow(10, float64(decimals))
	}
	if negative {
		val = -val
	}
	return t43IotRound(val, decimals+1), nil
}

// ---------------------------------------------------------------- CRC / 校验和与 4 协议帧真解码

// t43IotCRC16Modbus 标准 CRC-16/MODBUS（初值 0xFFFF，多项式 0xA001）
func t43IotCRC16Modbus(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&0x0001 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// t43IotCRC16HJ212 HJ212-2017 附录 A CRC16 算法（crc_reg = (crc_reg >> 8) ^ byte）
func t43IotCRC16HJ212(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc = (crc >> 8) ^ uint16(b)
		for i := 0; i < 8; i++ {
			if crc&0x0001 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

type t43IotDecodeResult struct {
	Protocol   string            `json:"protocol"`
	Station    string            `json:"station"`
	FuncCode   string            `json:"funcCode"`
	Timestamp  string            `json:"timestamp,omitempty"`
	ChecksumOK bool              `json:"checksumOk"`
	CrcValue   string            `json:"crcValue"`
	ByteLength int               `json:"byteLength"`
	Summary    string            `json:"summary"`
	Metrics    map[string]any    `json:"metrics"`
	Meta       map[string]string `json:"meta,omitempty"`
}

func t43IotDecodeFrame(protocol, rawFrame string) (*t43IotDecodeResult, error) {
	switch protocol {
	case t43IotProtoSL651:
		return t43IotDecodeSL651(rawFrame)
	case t43IotProtoSZY206:
		return t43IotDecodeSZY206(rawFrame)
	case t43IotProtoModbus:
		return t43IotDecodeModbusTCP(rawFrame)
	case t43IotProtoHJ212:
		return t43IotDecodeHJ212(rawFrame)
	default:
		return nil, fmt.Errorf("不支持的网关协议：%s", protocol)
	}
}

// t43IotDecodeSL651 解析 SL651-2014 水文遥测帧：7E7E + 中心站(1B) + 遥测站(5B BCD) + 密码(2B) + 功能码(1B) + 方向长度(2B) + STX(1B) + 正文(L) + ETX(1B) + CRC16(2B)
func t43IotDecodeSL651(rawFrame string) (*t43IotDecodeResult, error) {
	frame, err := t43IotParseHexFrame(rawFrame)
	if err != nil {
		return nil, err
	}
	if len(frame) < 17 {
		return nil, fmt.Errorf("SL651-2014 帧长度不足（至少 17 字节，当前 %d 字节）", len(frame))
	}
	if frame[0] != 0x7E || frame[1] != 0x7E {
		return nil, fmt.Errorf("SL651-2014 帧头校验失败：期望 7E7E，实际 %02X%02X", frame[0], frame[1])
	}
	centerAddr := frame[2]
	stationBCD, err := t43IotDecodeBCD(frame[3:8])
	if err != nil {
		return nil, fmt.Errorf("SL651-2014 遥测站地址解码失败：%v", err)
	}
	funcCode := frame[10]
	dirLen := binary.BigEndian.Uint16(frame[11:13])
	dir := (dirLen >> 12) & 0x0F
	bodyLen := int(dirLen & 0x0FFF)
	expectedTotal := 14 + bodyLen + 1 + 2
	if len(frame) != expectedTotal {
		return nil, fmt.Errorf("SL651-2014 帧长度与报文指示长度不符：声明正文 %d 字节（总长应为 %d），实际 %d 字节", bodyLen, expectedTotal, len(frame))
	}
	stx := frame[13]
	if stx != 0x02 && stx != 0x16 {
		return nil, fmt.Errorf("SL651-2014 STX 起始标识非法：0x%02X", stx)
	}
	etxPos := 14 + bodyLen
	etx := frame[etxPos]
	if etx != 0x03 && etx != 0x17 {
		return nil, fmt.Errorf("SL651-2014 ETX 结束标识非法：0x%02X", etx)
	}
	gotCRC := binary.BigEndian.Uint16(frame[etxPos+1 : etxPos+3])
	wantCRC := t43IotCRC16Modbus(frame[:etxPos+1])
	if gotCRC != wantCRC {
		return nil, fmt.Errorf("SL651-2014 CRC16 校验失败：期望 %04X，实际 %04X", wantCRC, gotCRC)
	}

	body := frame[14:etxPos]
	metrics := map[string]any{}
	meta := map[string]string{
		"centerStation": fmt.Sprintf("%02X", centerAddr),
		"direction":     "上行遥测",
	}
	if dir == 8 {
		meta["direction"] = "下行查询"
	}
	sendTimeStr := ""
	pos := 0
	if len(body) >= 8 {
		serialNo := binary.BigEndian.Uint16(body[0:2])
		meta["serialNo"] = strconv.Itoa(int(serialNo))
		if ts, tsErr := t43IotDecodeBCD(body[2:8]); tsErr == nil {
			sendTimeStr = fmt.Sprintf("20%s-%s-%s %s:%s:%s", ts[0:2], ts[2:4], ts[4:6], ts[6:8], ts[8:10], ts[10:12])
		}
		pos = 8
	}

	slTagNames := map[byte]string{
		0x20: "当前降水量(mm)",
		0x26: "累计降水量(mm)",
		0x37: "河道水位(m)",
		0x38: "电源电压(V)",
		0x39: "瞬时水位(m)",
		0x27: "瞬时流量(m³/s)",
	}
	for pos < len(body) {
		if pos+2 <= len(body) && body[pos] == 0xF0 && body[pos+1] == 0xF0 {
			if pos+7 <= len(body) {
				if obs, obsErr := t43IotDecodeBCD(body[pos+2 : pos+7]); obsErr == nil {
					meta["obsTime"] = fmt.Sprintf("20%s-%s-%s %s:%s", obs[0:2], obs[2:4], obs[4:6], obs[6:8], obs[8:10])
				}
				pos += 7
				continue
			}
			break
		}
		if pos+2 > len(body) {
			break
		}
		tag := body[pos]
		def := body[pos+1]
		byteLen := int((def >> 3) & 0x1F)
		decimals := int(def & 0x07)
		pos += 2
		if byteLen == 0 || pos+byteLen > len(body) {
			return nil, fmt.Errorf("SL651-2014 要素 0x%02X 数据长度越界", tag)
		}
		val, valErr := t43IotDecodeBCDFloat(body[pos:pos+byteLen], decimals)
		if valErr != nil {
			return nil, fmt.Errorf("SL651-2014 要素 0x%02X 解析失败：%v", tag, valErr)
		}
		label := slTagNames[tag]
		if label == "" {
			label = fmt.Sprintf("要素_%02X", tag)
		}
		metrics[label] = val
		pos += byteLen
	}

	summary := fmt.Sprintf("SL651-2014 站号 %s 功能码 %02X 校验通过（%d 项要素）", stationBCD, funcCode, len(metrics))
	return &t43IotDecodeResult{
		Protocol:   t43IotProtoSL651,
		Station:    stationBCD,
		FuncCode:   fmt.Sprintf("0x%02X", funcCode),
		Timestamp:  sendTimeStr,
		ChecksumOK: true,
		CrcValue:   fmt.Sprintf("%04X", gotCRC),
		ByteLength: len(frame),
		Summary:    t43IotTrunc(summary, 512),
		Metrics:    metrics,
		Meta:       meta,
	}, nil
}

// t43IotDecodeSZY206 解析 SZY206 水资源规约帧：68 + L(1B) + 68 + C(1B) + A(5B) + AFN(1B) + DATA + CS(1B) + 16
func t43IotDecodeSZY206(rawFrame string) (*t43IotDecodeResult, error) {
	frame, err := t43IotParseHexFrame(rawFrame)
	if err != nil {
		return nil, err
	}
	if len(frame) < 12 {
		return nil, fmt.Errorf("SZY206 帧长度不足（至少 12 字节，当前 %d 字节）", len(frame))
	}
	if frame[0] != 0x68 || frame[2] != 0x68 {
		return nil, fmt.Errorf("SZY206 起始定界符错误：期望 68 L 68，实际 %02X %02X %02X", frame[0], frame[1], frame[2])
	}
	if frame[len(frame)-1] != 0x16 {
		return nil, fmt.Errorf("SZY206 结束符错误：期望 16，实际 %02X", frame[len(frame)-1])
	}
	bodyLen := int(frame[1])
	if bodyLen < 7 || len(frame) != bodyLen+5 {
		return nil, fmt.Errorf("SZY206 长度域与总帧长不一致：声明数据区 %d 字节，总长 %d 字节", bodyLen, len(frame))
	}
	csPos := 3 + bodyLen
	var sum uint32
	for _, b := range frame[3:csPos] {
		sum += uint32(b)
	}
	wantCS := byte(sum & 0xFF)
	gotCS := frame[csPos]
	if gotCS != wantCS {
		return nil, fmt.Errorf("SZY206 校验和 CS 失败：期望 %02X，实际 %02X", wantCS, gotCS)
	}

	ctrl := frame[3]
	stationAddr, err := t43IotDecodeBCD(frame[4:9])
	if err != nil {
		stationAddr = hex.EncodeToString(frame[4:9])
	}
	afn := frame[9]
	userData := frame[10:csPos]
	metrics := map[string]any{}
	if len(userData) >= 4 {
		if flow, fErr := t43IotDecodeBCDFloat(userData[0:4], 3); fErr == nil {
			metrics["瞬时流量(m³/s)"] = flow
		}
	}
	if len(userData) >= 9 {
		if totalVol, vErr := t43IotDecodeBCDFloat(userData[4:9], 1); vErr == nil {
			metrics["累计水量(m³)"] = totalVol
		}
	}
	if len(userData) >= 12 {
		if lvl, lErr := t43IotDecodeBCDFloat(userData[9:12], 2); lErr == nil {
			metrics["水位(m)"] = lvl
		}
	}

	summary := fmt.Sprintf("SZY206 测站 %s AFN=%02X CS校验通过（%d 项要素）", stationAddr, afn, len(metrics))
	return &t43IotDecodeResult{
		Protocol:   t43IotProtoSZY206,
		Station:    stationAddr,
		FuncCode:   fmt.Sprintf("AFN=0x%02X", afn),
		ChecksumOK: true,
		CrcValue:   fmt.Sprintf("%02X", gotCS),
		ByteLength: len(frame),
		Summary:    t43IotTrunc(summary, 512),
		Metrics:    metrics,
		Meta: map[string]string{
			"controlByte": fmt.Sprintf("0x%02X", ctrl),
		},
	}, nil
}

// t43IotDecodeModbusTCP 解析 Modbus-TCP 响应帧：MBAP(TxID 2B + ProtoID 2B=0x0000 + Len 2B + UnitID 1B) + Func(03/04) + ByteCount + Registers
func t43IotDecodeModbusTCP(rawFrame string) (*t43IotDecodeResult, error) {
	frame, err := t43IotParseHexFrame(rawFrame)
	if err != nil {
		return nil, err
	}
	if len(frame) < 11 {
		return nil, fmt.Errorf("Modbus-TCP ADU 长度不足（至少 11 字节，当前 %d 字节）", len(frame))
	}
	txID := binary.BigEndian.Uint16(frame[0:2])
	protoID := binary.BigEndian.Uint16(frame[2:4])
	if protoID != 0x0000 {
		return nil, fmt.Errorf("Modbus-TCP ProtocolID 必须为 0000，实际 %04X", protoID)
	}
	mbapLen := int(binary.BigEndian.Uint16(frame[4:6]))
	if mbapLen < 5 || len(frame) != 6+mbapLen {
		return nil, fmt.Errorf("Modbus-TCP MBAP 长度域异常：声明后续 %d 字节，实际剩余 %d 字节", mbapLen, len(frame)-6)
	}
	unitID := frame[6]
	funcCode := frame[7]
	if funcCode != 0x03 && funcCode != 0x04 {
		return nil, fmt.Errorf("Modbus-TCP 仅支持功能码 03/04 寄存器读响应，实际 0x%02X", funcCode)
	}
	byteCount := int(frame[8])
	if byteCount < 2 || byteCount%2 != 0 || mbapLen != 3+byteCount {
		return nil, fmt.Errorf("Modbus-TCP 字节计数与 MBAP 长度不一致：ByteCount=%d，MBAP_Len=%d", byteCount, mbapLen)
	}

	regCount := byteCount / 2
	regs := make([]uint16, regCount)
	for i := 0; i < regCount; i++ {
		regs[i] = binary.BigEndian.Uint16(frame[9+i*2 : 11+i*2])
	}
	metrics := map[string]any{
		"registers": regs,
	}
	if regCount >= 1 {
		metrics["液位(m)"] = t43IotRound(float64(regs[0])/100.0, 2)
	}
	if regCount >= 2 {
		metrics["浊度(NTU)"] = t43IotRound(float64(regs[1])/100.0, 2)
	}
	if regCount >= 3 {
		metrics["管道压力(MPa)"] = t43IotRound(float64(regs[2])/1000.0, 3)
	}

	summary := fmt.Sprintf("Modbus-TCP 从站 #%d 功能码 %02X 解析 %d 个寄存器成功", unitID, funcCode, regCount)
	return &t43IotDecodeResult{
		Protocol:   t43IotProtoModbus,
		Station:    fmt.Sprintf("Unit-%02X", unitID),
		FuncCode:   fmt.Sprintf("0x%02X", funcCode),
		ChecksumOK: true,
		CrcValue:   fmt.Sprintf("MBAP-Len=%d", mbapLen),
		ByteLength: len(frame),
		Summary:    t43IotTrunc(summary, 512),
		Metrics:    metrics,
		Meta: map[string]string{
			"transactionId": fmt.Sprintf("0x%04X", txID),
		},
	}, nil
}

// t43IotDecodeHJ212 解析 HJ212-2017 环保污染源 ASCII 帧：## + 4位十进制长度 + 数据段 + 4位十六进制CRC16
func t43IotDecodeHJ212(rawFrame string) (*t43IotDecodeResult, error) {
	s := strings.TrimSpace(rawFrame)
	if len(s) < 12 || !strings.HasPrefix(s, "##") {
		return nil, errors.New("HJ212-2017 报文必须以 ## 开头且包含长度域与 CRC16")
	}
	lenStr := s[2:6]
	declaredLen, err := strconv.Atoi(lenStr)
	if err != nil || declaredLen <= 0 {
		return nil, fmt.Errorf("HJ212-2017 数据长度段非法：%q", lenStr)
	}
	if len(s) != 6+declaredLen+4 {
		return nil, fmt.Errorf("HJ212-2017 报文总长不匹配：声明数据段 %d 字节（总长应为 %d），实际 %d 字节", declaredLen, 10+declaredLen, len(s))
	}
	dataSeg := s[6 : 6+declaredLen]
	crcStr := strings.ToUpper(s[6+declaredLen:])
	gotCRC, err := strconv.ParseUint(crcStr, 16, 16)
	if err != nil {
		return nil, fmt.Errorf("HJ212-2017 CRC16 格式非法：%q", crcStr)
	}
	wantCRC := t43IotCRC16HJ212([]byte(dataSeg))
	if uint16(gotCRC) != wantCRC {
		return nil, fmt.Errorf("HJ212-2017 CRC16 校验失败：期望 %04X，实际 %s", wantCRC, crcStr)
	}

	cpIdx := strings.Index(dataSeg, "CP=&&")
	if cpIdx < 0 || !strings.HasSuffix(dataSeg, "&&") {
		return nil, errors.New("HJ212-2017 数据段缺少合法的 CP=&&...&& 载荷区")
	}
	headPart := strings.TrimSuffix(dataSeg[:cpIdx], ";")
	cpBody := strings.TrimSuffix(dataSeg[cpIdx+5:], "&&")

	meta := map[string]string{}
	for _, seg := range strings.Split(headPart, ";") {
		kv := strings.SplitN(strings.TrimSpace(seg), "=", 2)
		if len(kv) == 2 {
			meta[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}

	pollutantNames := map[string]string{
		"w01018": "COD(mg/L)",
		"COD":    "COD(mg/L)",
		"w21003": "氨氮NH3-N(mg/L)",
		"NH3":    "氨氮NH3-N(mg/L)",
		"w21001": "总氮TN(mg/L)",
		"w21011": "总磷TP(mg/L)",
		"w01001": "pH值",
		"w01010": "水温(℃)",
		"w01009": "溶解氧DO(mg/L)",
		"w00000": "污水流量(L/s)",
	}
	metrics := map[string]any{}
	dataTime := ""
	for _, grp := range strings.Split(cpBody, ";") {
		grp = strings.TrimSpace(grp)
		if grp == "" {
			continue
		}
		for _, item := range strings.Split(grp, ",") {
			kv := strings.SplitN(strings.TrimSpace(item), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.TrimSpace(kv[0])
			v := strings.TrimSpace(kv[1])
			if k == "DataTime" {
				dataTime = v
				continue
			}
			if strings.HasSuffix(k, "-Rtd") || strings.HasSuffix(k, "-Avg") {
				code := strings.TrimSuffix(strings.TrimSuffix(k, "-Rtd"), "-Avg")
				label := pollutantNames[code]
				if label == "" {
					label = code
				}
				if num, numErr := strconv.ParseFloat(v, 64); numErr == nil {
					metrics[label] = num
				} else {
					metrics[label] = v
				}
			}
		}
	}

	station := meta["MN"]
	if station == "" {
		station = "未知MN"
	}
	cn := meta["CN"]
	summary := fmt.Sprintf("HJ212-2017 MN=%s CN=%s CRC=%04X 校验通过（%d 项监测因子）", station, cn, wantCRC, len(metrics))
	return &t43IotDecodeResult{
		Protocol:   t43IotProtoHJ212,
		Station:    station,
		FuncCode:   "CN=" + cn,
		Timestamp:  dataTime,
		ChecksumOK: true,
		CrcValue:   fmt.Sprintf("%04X", wantCRC),
		ByteLength: len(s),
		Summary:    t43IotTrunc(summary, 512),
		Metrics:    metrics,
		Meta:       meta,
	}, nil
}

// t43IotSampleFrame 动态生成 4 种协议的合法带校验测试帧
func t43IotSampleFrame(protocol string) string {
	switch protocol {
	case t43IotProtoSL651:
		body := []byte{
			0x00, 0x01, // 流水号
			0x26, 0x12, 0x18, 0x10, 0x30, 0x00, // 发报时间 2026-12-18 10:30:00
			0x39, 0x23, 0x00, 0x00, 0x35, 0x80, // 瞬时水位 3.580 m (4字节 3位小数)
			0x20, 0x19, 0x00, 0x01, 0x25, // 当前降水量 12.5 mm (3字节 1位小数)
			0x38, 0x12, 0x12, 0x45, // 电源电压 12.45 V (2字节 2位小数)
		}
		frame := make([]byte, 0, 14+len(body)+3)
		frame = append(frame, 0x7E, 0x7E, 0x01, 0x00, 0x32, 0x05, 0x00, 0x01, 0x00, 0x01, 0x32)
		dirLen := uint16(len(body))
		frame = append(frame, byte(dirLen>>8), byte(dirLen&0xFF), 0x02)
		frame = append(frame, body...)
		frame = append(frame, 0x03)
		crc := t43IotCRC16Modbus(frame)
		frame = append(frame, byte(crc>>8), byte(crc&0xFF))
		return t43IotFormatHex(frame)
	case t43IotProtoSZY206:
		payload := []byte{
			0x00, 0x01, 0x25, 0x00, // 瞬时流量 12.500 m³/s
			0x00, 0x01, 0x23, 0x45, 0x60, // 累计水量 123456.0 m³
			0x00, 0x04, 0x25, // 水位 4.25 m
		}
		body := make([]byte, 0, 7+len(payload))
		body = append(body, 0xB0, 0x32, 0x05, 0x01, 0x00, 0x01, 0xC0)
		body = append(body, payload...)
		var sum uint32
		for _, b := range body {
			sum += uint32(b)
		}
		frame := make([]byte, 0, len(body)+5)
		frame = append(frame, 0x68, byte(len(body)), 0x68)
		frame = append(frame, body...)
		frame = append(frame, byte(sum&0xFF), 0x16)
		return t43IotFormatHex(frame)
	case t43IotProtoModbus:
		// 液位 3.85m (0x0181=385), 浊度 1.42NTU (0x008E=142), 压力 0.365MPa (0x016D=365)
		frame := []byte{
			0x00, 0x01, 0x00, 0x00, 0x00, 0x09, 0x01, 0x03, 0x06,
			0x01, 0x81, 0x00, 0x8E, 0x01, 0x6D,
		}
		return t43IotFormatHex(frame)
	case t43IotProtoHJ212:
		data := "QN=20261218103000001;ST=32;CN=2011;PW=123456;MN=SZ_WWTP01_001;Flag=5;CP=&&DataTime=20261218103000;w01018-Rtd=26.8,w01018-Flag=N;w21003-Rtd=1.18,w21003-Flag=N;w21001-Rtd=8.45,w21001-Flag=N&&"
		crc := t43IotCRC16HJ212([]byte(data))
		return fmt.Sprintf("##%04d%s%04X", len(data), data, crc)
	default:
		return ""
	}
}

// ---------------------------------------------------------------- 总览接口

func (h *H) t43IotOverview(c *gin.Context) {
	plantIDs, ok := t43IotScopePlants(c, c.Query("plantId"))
	if !ok {
		return
	}
	if len(plantIDs) == 0 {
		resp.OK(c, gin.H{
			"gatewayTotal":      0,
			"gatewayOnline":     0,
			"gatewayOffline":    0,
			"crcErrorTotal":     0,
			"activeMaintCount":  0,
			"stormTotalEvents":  0,
			"stormRawTotal":     0,
			"stormEmittedTotal": 0,
			"stormSuppressed":   0,
			"suppressionRate":   0.0,
			"offlineOpenCount":  0,
			"offlineDispatched": 0,
			"protocolDist":      []gin.H{},
			"actionDist":        []gin.H{},
		})
		return
	}

	var gws []T43IotGateway
	h.DB.Where("plant_id IN ?", plantIDs).Find(&gws)

	protoCounts := map[string]int{}
	onlineCnt, offlineCnt, crcErrTotal := 0, 0, 0
	for _, g := range gws {
		protoCounts[g.Protocol]++
		if g.OnlineStatus == "online" {
			onlineCnt++
		} else if g.OnlineStatus == "offline" {
			offlineCnt++
		}
		crcErrTotal += g.CrcErrorCount
	}
	protoOrder := []string{t43IotProtoSL651, t43IotProtoSZY206, t43IotProtoModbus, t43IotProtoHJ212}
	protoDist := make([]gin.H, 0, len(protoOrder))
	for _, p := range protoOrder {
		protoDist = append(protoDist, gin.H{"name": p, "count": protoCounts[p]})
	}

	now := bizNow()
	var activeMaint int64
	h.DB.Model(&T43IotMaintWindow{}).
		Where("plant_id IN ? AND status = ? AND start_at <= ? AND end_at >= ?", plantIDs, "active", now, now).
		Count(&activeMaint)

	var events []T43IotStormEvent
	h.DB.Where("plant_id IN ?", plantIDs).Find(&events)
	var rawTotal, emitTotal, suppTotal int
	actCounts := map[string]int{}
	for _, e := range events {
		rawTotal += e.RawCount
		emitTotal += e.EmittedCount
		suppTotal += e.SuppressedCount
		actCounts[e.Action]++
	}
	suppRate := 0.0
	if rawTotal > 0 {
		suppRate = t43IotRound(float64(suppTotal)*100.0/float64(rawTotal), 1)
	}
	actionDist := []gin.H{
		{"action": "masked_maint", "name": "维护窗全屏蔽", "count": actCounts["masked_maint"]},
		{"action": "suppressed_storm", "name": "风暴归并抑制", "count": actCounts["suppressed_storm"]},
		{"action": "passed", "name": "正常直通放行", "count": actCounts["passed"]},
	}

	var offOpen, offDisp int64
	h.DB.Model(&T43IotOfflineTask{}).Where("plant_id IN ? AND status = ?", plantIDs, "open").Count(&offOpen)
	h.DB.Model(&T43IotOfflineTask{}).Where("plant_id IN ? AND status = ?", plantIDs, "dispatched").Count(&offDisp)

	resp.OK(c, gin.H{
		"gatewayTotal":      len(gws),
		"gatewayOnline":     onlineCnt,
		"gatewayOffline":    offlineCnt,
		"crcErrorTotal":     crcErrTotal,
		"activeMaintCount":  activeMaint,
		"stormTotalEvents":  len(events),
		"stormRawTotal":     rawTotal,
		"stormEmittedTotal": emitTotal,
		"stormSuppressed":   suppTotal,
		"suppressionRate":   suppRate,
		"offlineOpenCount":  offOpen,
		"offlineDispatched": offDisp,
		"protocolDist":      protoDist,
		"actionDist":        actionDist,
	})
}

// ---------------------------------------------------------------- 网关管理与帧解码

func (h *H) t43IotGatewayList(c *gin.Context) {
	plantIDs, ok := t43IotScopePlants(c, c.Query("plantId"))
	if !ok {
		return
	}
	if len(plantIDs) == 0 {
		resp.OK(c, resp.Page{List: []T43IotGateway{}, Total: 0})
		return
	}
	q := h.DB.Model(&T43IotGateway{}).Where("plant_id IN ?", plantIDs)
	if p := strings.TrimSpace(c.Query("protocol")); p != "" {
		q = q.Where("protocol = ?", p)
	}
	if st := strings.TrimSpace(c.Query("onlineStatus")); st != "" {
		q = q.Where("online_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(gateway_code LIKE ? OR name LIKE ? OR station_code LIKE ? OR endpoint_addr LIKE ?)", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var list []T43IotGateway
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(plantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
		list[i].SampleFrame = t43IotSampleFrame(list[i].Protocol)
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

type t43IotGatewayIn struct {
	PlantID        uint   `json:"plantId"`
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	EndpointAddr   string `json:"endpointAddr"`
	StationCode    string `json:"stationCode"`
	HeartbeatSec   int    `json:"heartbeatSec"`
	SubDeviceCount int    `json:"subDeviceCount"`
	OnlineStatus   string `json:"onlineStatus"`
}

func (h *H) t43IotGatewayCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in t43IotGatewayIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "当前组织没有可维护厂站")
			return
		}
		in.PlantID = pid
	} else if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站注册网关")
		return
	}
	in.Name = t43IotTrunc(in.Name, 128)
	in.Protocol = strings.TrimSpace(in.Protocol)
	if in.Name == "" {
		resp.Fail(c, http.StatusBadRequest, "网关名称不能为空")
		return
	}
	if !t43IotAllowedProtos[in.Protocol] {
		resp.Fail(c, http.StatusBadRequest, "协议类型仅支持 SL651-2014 / SZY206 / Modbus-TCP / HJ212-2017")
		return
	}
	if in.HeartbeatSec <= 0 {
		in.HeartbeatSec = 60
	}
	if in.SubDeviceCount < 0 {
		in.SubDeviceCount = 0
	}
	if !t43IotAllowedStatuses[in.OnlineStatus] {
		in.OnlineStatus = "online"
	}
	gw := T43IotGateway{
		GatewayCode:    t43IotNextCode("GW"),
		PlantID:        in.PlantID,
		Name:           in.Name,
		Protocol:       in.Protocol,
		EndpointAddr:   t43IotTrunc(in.EndpointAddr, 128),
		StationCode:    t43IotTrunc(in.StationCode, 64),
		HeartbeatSec:   in.HeartbeatSec,
		SubDeviceCount: in.SubDeviceCount,
		OnlineStatus:   in.OnlineStatus,
	}
	if err := h.DB.Create(&gw).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建网关失败")
		return
	}
	gw.PlantName = h.plantNames(sc.PlantIDs)[gw.PlantID]
	gw.SampleFrame = t43IotSampleFrame(gw.Protocol)
	resp.OK(c, gw)
}

func (h *H) t43IotGatewayUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t43IotIDParam(c)
	if !ok {
		return
	}
	var gw T43IotGateway
	if h.DB.Limit(1).Find(&gw, id); gw.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "网关不存在")
		return
	}
	if !bizHasPlant(sc, gw.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站网关")
		return
	}
	var in t43IotGatewayIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if s := t43IotTrunc(in.Name, 128); s != "" {
		gw.Name = s
	}
	if s := strings.TrimSpace(in.Protocol); s != "" {
		if !t43IotAllowedProtos[s] {
			resp.Fail(c, http.StatusBadRequest, "协议类型仅支持 SL651-2014 / SZY206 / Modbus-TCP / HJ212-2017")
			return
		}
		gw.Protocol = s
	}
	if s := t43IotTrunc(in.EndpointAddr, 128); s != "" {
		gw.EndpointAddr = s
	}
	if s := t43IotTrunc(in.StationCode, 64); s != "" {
		gw.StationCode = s
	}
	if in.HeartbeatSec > 0 {
		gw.HeartbeatSec = in.HeartbeatSec
	}
	if in.SubDeviceCount >= 0 && in.SubDeviceCount != 0 {
		gw.SubDeviceCount = in.SubDeviceCount
	}
	if st := strings.TrimSpace(in.OnlineStatus); st != "" {
		if !t43IotAllowedStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "在线状态仅支持 online / offline / degraded")
			return
		}
		gw.OnlineStatus = st
	}
	if err := h.DB.Save(&gw).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新网关失败")
		return
	}
	gw.PlantName = h.plantNames(sc.PlantIDs)[gw.PlantID]
	gw.SampleFrame = t43IotSampleFrame(gw.Protocol)
	resp.OK(c, gw)
}

func (h *H) t43IotGatewayDecode(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t43IotIDParam(c)
	if !ok {
		return
	}
	var gw T43IotGateway
	if h.DB.Limit(1).Find(&gw, id); gw.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "网关不存在")
		return
	}
	if !bizHasPlant(sc, gw.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站网关")
		return
	}
	var in struct {
		RawFrame string `json:"rawFrame"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.RawFrame) == "" {
		resp.Fail(c, http.StatusBadRequest, "请提供待解码的原始报文 rawFrame")
		return
	}
	decoded, err := t43IotDecodeFrame(gw.Protocol, in.RawFrame)
	if err != nil {
		_ = h.DB.Model(&T43IotGateway{}).Where("id = ?", gw.ID).
			Update("crc_error_count", gorm.Expr("crc_error_count + 1")).Error
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	now := bizNow()
	gw.LastPacketAt = &now
	gw.LastDecodeSummary = decoded.Summary
	if err := h.DB.Model(&T43IotGateway{}).Where("id = ?", gw.ID).
		Updates(map[string]any{
			"last_packet_at":      now,
			"last_decode_summary": decoded.Summary,
		}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "刷新网关解码状态失败")
		return
	}
	gw.PlantName = h.plantNames(sc.PlantIDs)[gw.PlantID]
	gw.SampleFrame = t43IotSampleFrame(gw.Protocol)
	resp.OK(c, gin.H{"gateway": gw, "decoded": decoded})
}

// ---------------------------------------------------------------- 维护屏蔽窗口（≤ 72h 硬门禁）

func (h *H) t43IotMaintList(c *gin.Context) {
	plantIDs, ok := t43IotScopePlants(c, c.Query("plantId"))
	if !ok {
		return
	}
	if len(plantIDs) == 0 {
		resp.OK(c, resp.Page{List: []T43IotMaintWindow{}, Total: 0})
		return
	}
	q := h.DB.Model(&T43IotMaintWindow{}).Where("plant_id IN ?", plantIDs)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var list []T43IotMaintWindow
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(plantIDs)
	gwNames := map[uint]string{}
	var gws []T43IotGateway
	h.DB.Select("id, name").Where("plant_id IN ?", plantIDs).Find(&gws)
	for _, g := range gws {
		gwNames[g.ID] = g.Name
	}
	now := bizNow()
	for i := range list {
		if list[i].Status == "active" && list[i].EndAt.Before(now) {
			list[i].Status = "expired"
		}
		list[i].PlantName = names[list[i].PlantID]
		if list[i].GatewayID > 0 {
			list[i].GatewayName = gwNames[list[i].GatewayID]
		}
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

type t43IotMaintIn struct {
	PlantID    uint   `json:"plantId"`
	GatewayID  uint   `json:"gatewayId"`
	DeviceCode string `json:"deviceCode"`
	WindowType string `json:"windowType"`
	StartAt    string `json:"startAt"`
	EndAt      string `json:"endAt"`
	Reason     string `json:"reason"`
}

func (h *H) t43IotValidateMaintInput(sc *mw.Scope, in *t43IotMaintIn) (time.Time, time.Time, string) {
	if in.PlantID == 0 {
		return time.Time{}, time.Time{}, "请指定维护窗口所属厂站"
	}
	if !bizHasPlant(sc, in.PlantID) {
		return time.Time{}, time.Time{}, "FORBIDDEN:无权在该厂站设置维护屏蔽窗"
	}
	in.WindowType = strings.TrimSpace(in.WindowType)
	if in.WindowType == "" {
		in.WindowType = "仪表校准"
	}
	if !t43IotAllowedMaintTypes[in.WindowType] {
		return time.Time{}, time.Time{}, "维护类型仅支持：洗池冲洗、仪表校准、设备大修、停电检修"
	}
	if in.GatewayID > 0 {
		var gw T43IotGateway
		if h.DB.Limit(1).Find(&gw, in.GatewayID); gw.ID == 0 {
			return time.Time{}, time.Time{}, "关联的网关不存在"
		}
		if gw.PlantID != in.PlantID {
			return time.Time{}, time.Time{}, "关联网关不属于所选厂站"
		}
	}
	startAt, err := t43IotParseTime(in.StartAt)
	if err != nil {
		return time.Time{}, time.Time{}, "开始时间无效：" + err.Error()
	}
	endAt, err := t43IotParseTime(in.EndAt)
	if err != nil {
		return time.Time{}, time.Time{}, "结束时间无效：" + err.Error()
	}
	if !endAt.After(startAt) {
		return time.Time{}, time.Time{}, "结束时间必须严格晚于开始时间"
	}
	if endAt.Sub(startAt) > t43IotMaxMaintWindowDur {
		return time.Time{}, time.Time{}, "维护屏蔽窗口单次最长不可超过 72 小时，严禁永久静音"
	}
	return startAt, endAt, ""
}

func (h *H) t43IotMaintCreate(c *gin.Context) {
	b := bizGet(c)
	sc := b.sc
	var in t43IotMaintIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if in.PlantID == 0 && len(sc.PlantIDs) > 0 {
		if in.GatewayID > 0 {
			var gw T43IotGateway
			if h.DB.Limit(1).Find(&gw, in.GatewayID); gw.ID > 0 {
				in.PlantID = gw.PlantID
			}
		}
		if in.PlantID == 0 {
			pid, ok := bizPlantIDArg(c, "")
			if ok {
				in.PlantID = pid
			}
		}
	}
	startAt, endAt, errMsg := h.t43IotValidateMaintInput(sc, &in)
	if errMsg != "" {
		if strings.HasPrefix(errMsg, "FORBIDDEN:") {
			resp.Fail(c, http.StatusForbidden, strings.TrimPrefix(errMsg, "FORBIDDEN:"))
			return
		}
		resp.Fail(c, http.StatusBadRequest, errMsg)
		return
	}
	status := "active"
	if endAt.Before(bizNow()) {
		status = "expired"
	}
	win := T43IotMaintWindow{
		WindowCode: t43IotNextCode("MW"),
		PlantID:    in.PlantID,
		GatewayID:  in.GatewayID,
		DeviceCode: t43IotTrunc(in.DeviceCode, 64),
		WindowType: in.WindowType,
		StartAt:    startAt,
		EndAt:      endAt,
		Status:     status,
		Reason:     t43IotTrunc(in.Reason, 255),
		CreatedBy:  t43IotActorName(b),
	}
	if err := h.DB.Create(&win).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建维护屏蔽窗口失败")
		return
	}
	win.PlantName = h.plantNames(sc.PlantIDs)[win.PlantID]
	resp.OK(c, win)
}

func (h *H) t43IotMaintUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t43IotIDParam(c)
	if !ok {
		return
	}
	var win T43IotMaintWindow
	if h.DB.Limit(1).Find(&win, id); win.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "维护屏蔽窗口不存在")
		return
	}
	if !bizHasPlant(sc, win.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权修改该厂站维护屏蔽窗口")
		return
	}
	if win.Status == "cancelled" {
		resp.Fail(c, http.StatusBadRequest, "已取消的维护窗口不可再修改")
		return
	}
	var in t43IotMaintIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	in.PlantID = win.PlantID
	if in.WindowType == "" {
		in.WindowType = win.WindowType
	}
	startAt, endAt, errMsg := h.t43IotValidateMaintInput(sc, &in)
	if errMsg != "" {
		resp.Fail(c, http.StatusBadRequest, strings.TrimPrefix(errMsg, "FORBIDDEN:"))
		return
	}
	win.GatewayID = in.GatewayID
	win.DeviceCode = t43IotTrunc(in.DeviceCode, 64)
	win.WindowType = in.WindowType
	win.StartAt = startAt
	win.EndAt = endAt
	if s := t43IotTrunc(in.Reason, 255); s != "" {
		win.Reason = s
	}
	if endAt.Before(bizNow()) {
		win.Status = "expired"
	} else {
		win.Status = "active"
	}
	if err := h.DB.Save(&win).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "修改维护屏蔽窗口失败")
		return
	}
	win.PlantName = h.plantNames(sc.PlantIDs)[win.PlantID]
	resp.OK(c, win)
}

func (h *H) t43IotMaintCancel(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t43IotIDParam(c)
	if !ok {
		return
	}
	var win T43IotMaintWindow
	if h.DB.Limit(1).Find(&win, id); win.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "维护屏蔽窗口不存在")
		return
	}
	if !bizHasPlant(sc, win.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权取消该厂站维护屏蔽窗口")
		return
	}
	if win.Status == "cancelled" {
		resp.Fail(c, http.StatusBadRequest, "该维护窗口已处于取消状态")
		return
	}
	win.Status = "cancelled"
	if err := h.DB.Model(&T43IotMaintWindow{}).Where("id = ?", win.ID).Update("status", "cancelled").Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "取消维护窗口失败")
		return
	}
	win.PlantName = h.plantNames(sc.PlantIDs)[win.PlantID]
	resp.OK(c, win)
}

// ---------------------------------------------------------------- 两级告警风暴抑制引擎

func (h *H) t43IotStormEvents(c *gin.Context) {
	plantIDs, ok := t43IotScopePlants(c, c.Query("plantId"))
	if !ok {
		return
	}
	if len(plantIDs) == 0 {
		resp.OK(c, resp.Page{List: []T43IotStormEvent{}, Total: 0})
		return
	}
	q := h.DB.Model(&T43IotStormEvent{}).Where("plant_id IN ?", plantIDs)
	if act := strings.TrimSpace(c.Query("action")); act != "" {
		q = q.Where("action = ?", act)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var list []T43IotStormEvent
	q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(plantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

type t43IotStormItem struct {
	DeviceCode string `json:"deviceCode"`
	DeviceName string `json:"deviceName"`
	Level      int    `json:"level"`
	Category   string `json:"category"`
	Title      string `json:"title"`
	ValueNote  string `json:"valueNote"`
}

type t43IotStormIngestIn struct {
	PlantID   uint              `json:"plantId"`
	GatewayID uint              `json:"gatewayId"`
	Items     []t43IotStormItem `json:"items"`
}

func t43IotMatchMaintWindow(tx *gorm.DB, plantID, gatewayID uint, devCodes map[string]bool, now time.Time) *T43IotMaintWindow {
	var wins []T43IotMaintWindow
	tx.Where("plant_id = ? AND status = ? AND start_at <= ? AND end_at >= ?", plantID, "active", now, now).
		Order("id asc").Find(&wins)
	for i := range wins {
		w := &wins[i]
		// 厂站级全屏蔽窗
		if w.GatewayID == 0 && w.DeviceCode == "" {
			return w
		}
		// 网关级屏蔽窗
		if gatewayID > 0 && w.GatewayID == gatewayID && w.DeviceCode == "" {
			return w
		}
		// 设备级屏蔽窗
		if w.DeviceCode != "" && devCodes[w.DeviceCode] {
			if w.GatewayID == 0 || gatewayID == 0 || w.GatewayID == gatewayID {
				return w
			}
		}
	}
	return nil
}

func (h *H) t43IotStormIngest(c *gin.Context) {
	sc := mw.Get(c)
	var in t43IotStormIngestIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if len(in.Items) == 0 {
		resp.Fail(c, http.StatusBadRequest, "告警条目 items 不能为空")
		return
	}

	var gw T43IotGateway
	if in.GatewayID > 0 {
		if h.DB.Limit(1).Find(&gw, in.GatewayID); gw.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "关联网关不存在")
			return
		}
		if in.PlantID == 0 {
			in.PlantID = gw.PlantID
		} else if in.PlantID != gw.PlantID {
			resp.Fail(c, http.StatusBadRequest, "关联网关与所属厂站不一致")
			return
		}
	}
	if in.PlantID == 0 {
		pid, ok := bizPlantIDArg(c, "")
		if !ok {
			resp.Fail(c, http.StatusForbidden, "当前组织没有可操作厂站")
			return
		}
		in.PlantID = pid
	}
	if !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站告警风暴引擎")
		return
	}

	gwName := "厂站直连接入"
	if gw.ID > 0 {
		gwName = gw.Name
	}

	devCodes := map[string]bool{}
	for i := range in.Items {
		in.Items[i].DeviceCode = strings.TrimSpace(in.Items[i].DeviceCode)
		in.Items[i].DeviceName = strings.TrimSpace(in.Items[i].DeviceName)
		in.Items[i].Category = strings.TrimSpace(in.Items[i].Category)
		in.Items[i].Title = strings.TrimSpace(in.Items[i].Title)
		in.Items[i].ValueNote = strings.TrimSpace(in.Items[i].ValueNote)
		if in.Items[i].Level < 1 || in.Items[i].Level > 3 {
			in.Items[i].Level = 2
		}
		if in.Items[i].Category == "" {
			in.Items[i].Category = "设备"
		}
		if in.Items[i].Title == "" {
			in.Items[i].Title = fmt.Sprintf("%s 测点异常", in.Items[i].DeviceName)
		}
		if in.Items[i].DeviceCode != "" {
			devCodes[in.Items[i].DeviceCode] = true
		}
	}

	now := bizNow()
	var event T43IotStormEvent
	var createdAlarms []model.Alarm

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		orgPath := t43IotPlantOrgPath(tx, in.PlantID)

		// ① 一级抑制：命中生效维护屏蔽窗口 -> 0 告警写入
		if matchedWin := t43IotMatchMaintWindow(tx, in.PlantID, in.GatewayID, devCodes, now); matchedWin != nil {
			detail := bizJSON(gin.H{
				"windowCode": matchedWin.WindowCode,
				"windowType": matchedWin.WindowType,
				"reason":     matchedWin.Reason,
				"masked":     in.Items,
			})
			event = T43IotStormEvent{
				EventCode:       t43IotNextCode("STM"),
				PlantID:         in.PlantID,
				GatewayID:       in.GatewayID,
				GatewayName:     t43IotTrunc(gwName, 128),
				Action:          "masked_maint",
				RawCount:        len(in.Items),
				EmittedCount:    0,
				SuppressedCount: len(in.Items),
				RootAlarmID:     0,
				Summary:         t43IotTrunc(fmt.Sprintf("命中维护屏蔽窗 %s（%s），屏蔽 %d 条告警", matchedWin.WindowCode, matchedWin.WindowType, len(in.Items)), 512),
				DetailJson:      detail,
				OccurredAt:      now,
			}
			return tx.Create(&event).Error
		}

		// ② 二级抑制：网关离线或同批并发 ≥3 条 -> 单条根因归并告警
		if (gw.ID > 0 && gw.OnlineStatus == "offline") || len(in.Items) >= 3 {
			minLevel := in.Items[0].Level
			subSummaries := make([]string, 0, len(in.Items))
			for _, it := range in.Items {
				if it.Level < minLevel {
					minLevel = it.Level
				}
				subSummaries = append(subSummaries, fmt.Sprintf("%s(%s): %s [%s]", it.DeviceName, it.DeviceCode, it.Title, it.ValueNote))
			}
			suppressedItems := []t43IotStormItem{}
			if len(in.Items) > 1 {
				suppressedItems = in.Items[1:]
			}
			causeReason := "同网关并发告警风暴归并"
			if gw.ID > 0 && gw.OnlineStatus == "offline" {
				causeReason = fmt.Sprintf("关联网关[%s]离线引发级联告警归并", gw.Name)
			}
			evidenceJSON := bizJSON(gin.H{
				"cause":           causeReason,
				"gatewayCode":     gw.GatewayCode,
				"rawCount":        len(in.Items),
				"suppressedItems": suppressedItems,
			})
			rootAlarm := model.Alarm{
				PlantID:  in.PlantID,
				OrgPath:  orgPath,
				Level:    minLevel,
				Category: in.Items[0].Category,
				Source:   "rule",
				Title:    t43IotTrunc(fmt.Sprintf("[%s] %s（合并 %d 条子告警）", causeReason, in.Items[0].Title, len(in.Items)), 255),
				Content:  t43IotTrunc(strings.Join(subSummaries, "；"), 1000),
				Evidence: evidenceJSON,
				Status:   "open",
			}
			if err := tx.Create(&rootAlarm).Error; err != nil {
				return err
			}
			createdAlarms = append(createdAlarms, rootAlarm)

			event = T43IotStormEvent{
				EventCode:       t43IotNextCode("STM"),
				PlantID:         in.PlantID,
				GatewayID:       in.GatewayID,
				GatewayName:     t43IotTrunc(gwName, 128),
				Action:          "suppressed_storm",
				RawCount:        len(in.Items),
				EmittedCount:    1,
				SuppressedCount: len(in.Items) - 1,
				RootAlarmID:     rootAlarm.ID,
				Summary:         t43IotTrunc(fmt.Sprintf("%s：原始 %d 条归并为 1 条根因告警(#%d)，抑制 %d 条次生告警", causeReason, len(in.Items), rootAlarm.ID, len(in.Items)-1), 512),
				DetailJson:      evidenceJSON,
				OccurredAt:      now,
			}
			return tx.Create(&event).Error
		}

		// ③ 正常直通放行：逐条写入 model.Alarm
		var alarmIDs []uint
		for _, it := range in.Items {
			al := model.Alarm{
				PlantID:  in.PlantID,
				OrgPath:  orgPath,
				Level:    it.Level,
				Category: it.Category,
				Source:   "rule",
				Title:    t43IotTrunc(it.Title, 255),
				Content:  t43IotTrunc(fmt.Sprintf("设备 %s(%s) 上报：%s", it.DeviceName, it.DeviceCode, it.ValueNote), 512),
				Evidence: bizJSON(it),
				Status:   "open",
			}
			if err := tx.Create(&al).Error; err != nil {
				return err
			}
			createdAlarms = append(createdAlarms, al)
			alarmIDs = append(alarmIDs, al.ID)
		}
		var rootID uint
		if len(alarmIDs) > 0 {
			rootID = alarmIDs[0]
		}
		event = T43IotStormEvent{
			EventCode:       t43IotNextCode("STM"),
			PlantID:         in.PlantID,
			GatewayID:       in.GatewayID,
			GatewayName:     t43IotTrunc(gwName, 128),
			Action:          "passed",
			RawCount:        len(in.Items),
			EmittedCount:    len(in.Items),
			SuppressedCount: 0,
			RootAlarmID:     rootID,
			Summary:         t43IotTrunc(fmt.Sprintf("常规零星告警直通放行，写入 %d 条预警记录", len(in.Items)), 512),
			DetailJson:      bizJSON(gin.H{"alarmIds": alarmIDs, "items": in.Items}),
			OccurredAt:      now,
		}
		return tx.Create(&event).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行告警风暴抑制引擎失败："+err.Error())
		return
	}
	event.PlantName = h.plantNames(sc.PlantIDs)[event.PlantID]
	resp.OK(c, gin.H{"event": event, "alarms": createdAlarms})
}

// ---------------------------------------------------------------- 持续离线扫描与自动派单

func (h *H) t43IotOfflineList(c *gin.Context) {
	plantIDs, ok := t43IotScopePlants(c, c.Query("plantId"))
	if !ok {
		return
	}
	if len(plantIDs) == 0 {
		resp.OK(c, resp.Page{List: []T43IotOfflineTask{}, Total: 0})
		return
	}
	q := h.DB.Model(&T43IotOfflineTask{}).Where("plant_id IN ?", plantIDs)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(task_code LIKE ? OR iot_code LIKE ? OR device_name LIKE ? OR work_order_code LIKE ?)", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var list []T43IotOfflineTask
	q.Order("offline_hours desc, id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(plantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) t43IotOfflineScan(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.Fail(c, http.StatusForbidden, "当前组织没有可扫描厂站")
		return
	}
	var in struct {
		PlantID        uint    `json:"plantId"`
		ThresholdHours float64 `json:"thresholdHours"`
	}
	_ = c.ShouldBindJSON(&in)
	if in.ThresholdHours <= 0 {
		in.ThresholdHours = t43IotDefaultScanHours
	}
	targetPlants := sc.PlantIDs
	if in.PlantID > 0 {
		if !bizHasPlant(sc, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权扫描该厂站离线设备")
			return
		}
		targetPlants = []uint{in.PlantID}
	}

	now := bizNow()
	cutoff := now.Add(-time.Duration(in.ThresholdHours * float64(time.Hour)))
	created, updated, skippedMaint, recovered := 0, 0, 0, 0

	if h.DB.Migrator().HasTable(&IotDevice{}) {
		var devs []IotDevice
		h.DB.Where("plant_id IN ?", targetPlants).Order("id asc").Find(&devs)
		var gws []T43IotGateway
		h.DB.Where("plant_id IN ?", targetPlants).Order("id asc").Find(&gws)
		plantGW := map[uint]uint{}
		for _, g := range gws {
			if plantGW[g.PlantID] == 0 {
				plantGW[g.PlantID] = g.ID
			}
		}

		err := h.DB.Transaction(func(tx *gorm.DB) error {
			for _, dev := range devs {
				if dev.Online {
					res := tx.Model(&T43IotOfflineTask{}).
						Where("plant_id = ? AND iot_code = ? AND status = ?", dev.PlantID, dev.IotCode, "open").
						Updates(map[string]any{"status": "recovered", "note": "设备心跳已恢复在线"})
					if res.Error != nil {
						return res.Error
					}
					recovered += int(res.RowsAffected)
					continue
				}
				if dev.LastSeen == nil || dev.LastSeen.After(cutoff) {
					continue
				}
				offlineHours := t43IotRound(now.Sub(*dev.LastSeen).Hours(), 1)
				if offlineHours < in.ThresholdHours {
					continue
				}
				var existing T43IotOfflineTask
				tx.Where("plant_id = ? AND iot_code = ? AND status IN ?", dev.PlantID, dev.IotCode, []string{"open", "dispatched"}).
					Order("id desc").Limit(1).Find(&existing)
				gwID := existing.GatewayID
				if gwID == 0 {
					gwID = plantGW[dev.PlantID]
				}
				// 跳过当前处于生效维护屏蔽窗的设备
				if mwWin := t43IotMatchMaintWindow(tx, dev.PlantID, gwID, map[string]bool{dev.IotCode: true}, now); mwWin != nil {
					skippedMaint++
					continue
				}

				note := fmt.Sprintf("设备持续离线 %.1f 小时（阈值 %.1f 小时）", offlineHours, in.ThresholdHours)
				if existing.ID > 0 {
					if err := tx.Model(&T43IotOfflineTask{}).Where("id = ?", existing.ID).Updates(map[string]any{
						"device_name":   t43IotTrunc(dev.Name, 128),
						"target_type":   t43IotTrunc(dev.TargetType, 32),
						"offline_hours": offlineHours,
						"last_seen_at":  dev.LastSeen,
						"note":          t43IotTrunc(note, 255),
					}).Error; err != nil {
						return err
					}
					updated++
				} else {
					task := T43IotOfflineTask{
						TaskCode:     t43IotNextCode("OFF"),
						PlantID:      dev.PlantID,
						GatewayID:    gwID,
						IotCode:      dev.IotCode,
						DeviceName:   t43IotTrunc(dev.Name, 128),
						TargetType:   t43IotTrunc(dev.TargetType, 32),
						OfflineHours: offlineHours,
						LastSeenAt:   dev.LastSeen,
						Status:       "open",
						Note:         t43IotTrunc(note, 255),
					}
					if err := tx.Create(&task).Error; err != nil {
						return err
					}
					created++
				}
			}
			return nil
		})
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "扫描离线设备失败："+err.Error())
			return
		}
	}

	resp.OK(c, gin.H{
		"thresholdHours": in.ThresholdHours,
		"created":        created,
		"updated":        updated,
		"skippedMaint":   skippedMaint,
		"recovered":      recovered,
	})
}

func (h *H) t43IotOfflineToWO(c *gin.Context) {
	b := bizGet(c)
	sc := b.sc
	id, ok := t43IotIDParam(c)
	if !ok {
		return
	}
	var task T43IotOfflineTask
	if h.DB.Limit(1).Find(&task, id); task.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "离线待办任务不存在")
		return
	}
	if !bizHasPlant(sc, task.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站离线任务")
		return
	}
	if task.WorkOrderID > 0 || task.Status == "dispatched" || task.Status == "recovered" {
		resp.Fail(c, http.StatusBadRequest, t43IotErrAlreadyDispatched.Error())
		return
	}

	actor := t43IotActorName(b)
	now := bizNow()
	due := now.Add(24 * time.Hour)
	var wo model.WorkOrder

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		lastSeenTxt := "未知"
		if task.LastSeenAt != nil {
			lastSeenTxt = task.LastSeenAt.In(bizLoc).Format("2006-01-02 15:04:05")
		}
		wo = model.WorkOrder{
			Code:     t43IotNextCode("WO-IOT"),
			PlantID:  task.PlantID,
			OrgPath:  t43IotPlantOrgPath(tx, task.PlantID),
			Type:     "维修",
			Title:    t43IotTrunc(fmt.Sprintf("物联离线处置：%s (%s)", task.DeviceName, task.IotCode), 255),
			Content:  fmt.Sprintf("物联网终端 %s（%s，类型 %s）持续离线 %.1f 小时，最后心跳 %s。说明：%s", task.DeviceName, task.IotCode, task.TargetType, task.OfflineHours, lastSeenTxt, task.Note),
			Priority: 2,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		res := tx.Model(&T43IotOfflineTask{}).
			Where("id = ? AND work_order_id = 0 AND status = ?", task.ID, "open").
			Updates(map[string]any{
				"work_order_id":   wo.ID,
				"work_order_code": wo.Code,
				"status":          "dispatched",
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t43IotErrAlreadyDispatched
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			_ = tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     task.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       actor,
				Opinion:     fmt.Sprintf("IoT 离线扫描自动派单（离线 %.1f 小时）", task.OfflineHours),
			}).Error
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, t43IotErrAlreadyDispatched) {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "离线任务自动派单失败")
		return
	}

	task.WorkOrderID = wo.ID
	task.WorkOrderCode = wo.Code
	task.Status = "dispatched"
	task.PlantName = h.plantNames(sc.PlantIDs)[task.PlantID]
	resp.OK(c, gin.H{"task": task, "workOrder": wo})
}

func (h *H) t43IotCalibrate(c *gin.Context) {
	if !h.DemoSeedEnabled() {
		resp.Fail(c, http.StatusForbidden, "当前环境已禁用演示数据初始化（SW_SEED_DEMO=false）")
		return
	}
	if err := PolishT43IotDemoData(h.DB); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "初始化 IoT 网关演示数据失败："+err.Error())
		return
	}
	var gwCnt, mwCnt, stCnt, offCnt int64
	h.DB.Model(&T43IotGateway{}).Count(&gwCnt)
	h.DB.Model(&T43IotMaintWindow{}).Count(&mwCnt)
	h.DB.Model(&T43IotStormEvent{}).Count(&stCnt)
	h.DB.Model(&T43IotOfflineTask{}).Count(&offCnt)
	resp.OK(c, gin.H{
		"gateways":     gwCnt,
		"maintWindows": mwCnt,
		"stormEvents":  stCnt,
		"offlineTasks": offCnt,
	})
}

// ---------------------------------------------------------------- 幂等演示数据校准

// PolishT43IotDemoData 幂等写入 4 种国标协议网关、维护屏蔽窗、告警风暴抑制流水与离线派单样本。
// 空库守卫：无 plants 表或厂站 count=0 时直接返回 nil，不创建任何表。
func PolishT43IotDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}
	if err := db.AutoMigrate(
		&T43IotGateway{},
		&T43IotMaintWindow{},
		&T43IotStormEvent{},
		&T43IotOfflineTask{},
	); err != nil {
		return err
	}

	var ps []model.Plant
	if err := db.Order("id asc").Limit(2).Find(&ps).Error; err != nil || len(ps) == 0 {
		return err
	}
	p0 := ps[0]
	p1 := ps[len(ps)-1]
	now := bizNow()

	return db.Transaction(func(tx *gorm.DB) error {
		pktAt1 := now.Add(-6 * time.Minute)
		pktAt2 := now.Add(-12 * time.Minute)
		pktAt3 := now.Add(-4 * time.Minute)
		pktAt4 := now.Add(-2 * time.Minute)

		gws := []T43IotGateway{
			{
				GatewayCode:       "GW-T43-SL651",
				PlantID:           p0.ID,
				Name:              p0.Name + "水文遥测RTU网关",
				Protocol:          t43IotProtoSL651,
				EndpointAddr:      "10.32.10.21:5020",
				StationCode:       "0032050001",
				HeartbeatSec:      60,
				SubDeviceCount:    8,
				OnlineStatus:      "online",
				LastPacketAt:      &pktAt1,
				LastDecodeSummary: "SL651-2014 站号 0032050001 功能码 32 校验通过（瞬时水位 3.58m / 降水量 12.5mm）",
			},
			{
				GatewayCode:       "GW-T43-SZY206",
				PlantID:           p0.ID,
				Name:              p0.Name + "取排水资源RTU网关",
				Protocol:          t43IotProtoSZY206,
				EndpointAddr:      "10.32.10.22:5021",
				StationCode:       "3205010001",
				HeartbeatSec:      120,
				SubDeviceCount:    6,
				OnlineStatus:      "online",
				LastPacketAt:      &pktAt2,
				LastDecodeSummary: "SZY206 测站 3205010001 AFN=C0 CS校验通过（瞬时流量 12.500m³/s / 累计 123456m³）",
			},
			{
				GatewayCode:       "GW-T43-MODBUS",
				PlantID:           p1.ID,
				Name:              p1.Name + "PLC工艺采集网关",
				Protocol:          t43IotProtoModbus,
				EndpointAddr:      "10.32.20.15:502",
				StationCode:       "Unit-01",
				HeartbeatSec:      30,
				SubDeviceCount:    16,
				OnlineStatus:      "degraded",
				LastPacketAt:      &pktAt3,
				CrcErrorCount:     1,
				LastDecodeSummary: "Modbus-TCP 从站 #1 功能码 03 解析 3 个寄存器成功（液位 3.85m / 浊度 1.42NTU）",
			},
			{
				GatewayCode:       "GW-T43-HJ212",
				PlantID:           p1.ID,
				Name:              p1.Name + "排口在线数采仪网关",
				Protocol:          t43IotProtoHJ212,
				EndpointAddr:      "10.32.20.30:9001",
				StationCode:       "SZ_WWTP01_001",
				HeartbeatSec:      60,
				SubDeviceCount:    5,
				OnlineStatus:      "online",
				LastPacketAt:      &pktAt4,
				LastDecodeSummary: "HJ212-2017 MN=SZ_WWTP01_001 CN=2011 CRC 校验通过（COD 26.8mg/L / 氨氮 1.18mg/L）",
			},
		}

		gwIDByCode := map[string]uint{}
		for _, item := range gws {
			var exist T43IotGateway
			if tx.Where("gateway_code = ?", item.GatewayCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				gwIDByCode[item.GatewayCode] = item.ID
			} else {
				gwIDByCode[item.GatewayCode] = exist.ID
			}
		}

		wins := []T43IotMaintWindow{
			{
				WindowCode: "MW-T43-DEMO-01",
				PlantID:    p0.ID,
				GatewayID:  gwIDByCode["GW-T43-SL651"],
				DeviceCode: "IOT-COD-OUT-01",
				WindowType: "仪表校准",
				StartAt:    now.Add(-2 * time.Hour),
				EndAt:      now.Add(10 * time.Hour),
				Status:     "active",
				Reason:     "出水在线 COD/氨氮分析仪标液核查与管路清洗（12小时窗口）",
				CreatedBy:  "运维主管",
			},
			{
				WindowCode: "MW-T43-DEMO-02",
				PlantID:    p1.ID,
				GatewayID:  gwIDByCode["GW-T43-MODBUS"],
				DeviceCode: "IOT-TURB-02",
				WindowType: "洗池冲洗",
				StartAt:    now.Add(-36 * time.Hour),
				EndAt:      now.Add(-24 * time.Hour),
				Status:     "expired",
				Reason:     "二沉池排泥冲洗与浊度计探头维护（已结束归档）",
				CreatedBy:  "运行班长",
			},
		}
		for _, item := range wins {
			var exist T43IotMaintWindow
			if tx.Where("window_code = ?", item.WindowCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		events := []T43IotStormEvent{
			{
				EventCode:       "STM-T43-DEMO-01",
				PlantID:         p0.ID,
				GatewayID:       gwIDByCode["GW-T43-SL651"],
				GatewayName:     p0.Name + "水文遥测RTU网关",
				Action:          "masked_maint",
				RawCount:        4,
				EmittedCount:    0,
				SuppressedCount: 4,
				Summary:         "命中维护屏蔽窗 MW-T43-DEMO-01（仪表校准），屏蔽 4 条标液核查瞬态告警",
				DetailJson:      bizJSON(gin.H{"windowCode": "MW-T43-DEMO-01", "deviceCode": "IOT-COD-OUT-01"}),
				OccurredAt:      now.Add(-45 * time.Minute),
			},
			{
				EventCode:       "STM-T43-DEMO-02",
				PlantID:         p1.ID,
				GatewayID:       gwIDByCode["GW-T43-MODBUS"],
				GatewayName:     p1.Name + "PLC工艺采集网关",
				Action:          "suppressed_storm",
				RawCount:        6,
				EmittedCount:    1,
				SuppressedCount: 5,
				Summary:         "同网关并发告警风暴归并：原始 6 条归并为 1 条根因告警，抑制 5 条次生告警",
				DetailJson:      bizJSON(gin.H{"cause": "PLC 通信瞬断引发多点位并发抖动", "rawCount": 6}),
				OccurredAt:      now.Add(-25 * time.Minute),
			},
			{
				EventCode:       "STM-T43-DEMO-03",
				PlantID:         p1.ID,
				GatewayID:       gwIDByCode["GW-T43-HJ212"],
				GatewayName:     p1.Name + "排口在线数采仪网关",
				Action:          "passed",
				RawCount:        1,
				EmittedCount:    1,
				SuppressedCount: 0,
				Summary:         "常规零星告警直通放行，写入 1 条预警记录",
				DetailJson:      bizJSON(gin.H{"items": []string{"排口总氮瞬时波动预警"}}),
				OccurredAt:      now.Add(-10 * time.Minute),
			},
		}
		for _, item := range events {
			var exist T43IotStormEvent
			if tx.Where("event_code = ?", item.EventCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		seen1 := now.Add(-7*time.Hour - 30*time.Minute)
		seen2 := now.Add(-14 * time.Hour)
		// 预先为第 2 条已派单样本准备幂等工单
		woCode := "WO-T43-DEMO-02"
		var demoWO model.WorkOrder
		if tx.Where("code = ?", woCode).Limit(1).Find(&demoWO); demoWO.ID == 0 {
			due := now.Add(12 * time.Hour)
			demoWO = model.WorkOrder{
				Code:     woCode,
				PlantID:  p1.ID,
				OrgPath:  t43IotPlantOrgPath(tx, p1.ID),
				Type:     "维修",
				Title:    "物联离线处置：二沉池泥位计终端 (IOT-SLUDGE-02)",
				Content:  "持续离线 14.0 小时，已由 IoT 离线巡检闭环自动派单检修供电及 4G 模块。",
				Priority: 2,
				Status:   "pending",
				Creator:  "系统值守",
				DueAt:    &due,
			}
			if err := tx.Create(&demoWO).Error; err != nil {
				return err
			}
		}

		tasks := []T43IotOfflineTask{
			{
				TaskCode:     "OFF-T43-DEMO-01",
				PlantID:      p0.ID,
				GatewayID:    gwIDByCode["GW-T43-SZY206"],
				IotCode:      "IOT-FLOW-IN-01",
				DeviceName:   p0.Name + "进水电磁流量计终端",
				TargetType:   "monitor",
				OfflineHours: 7.5,
				LastSeenAt:   &seen1,
				Status:       "open",
				Note:         "设备持续离线 7.5 小时（阈值 4.0 小时），待确认派发维修工单",
			},
			{
				TaskCode:      "OFF-T43-DEMO-02",
				PlantID:       p1.ID,
				GatewayID:     gwIDByCode["GW-T43-MODBUS"],
				IotCode:       "IOT-SLUDGE-02",
				DeviceName:    p1.Name + "二沉池泥位计终端",
				TargetType:    "plant_device",
				OfflineHours:  14.0,
				LastSeenAt:    &seen2,
				Status:        "dispatched",
				WorkOrderID:   demoWO.ID,
				WorkOrderCode: demoWO.Code,
				Note:          "设备持续离线 14.0 小时，已自动派发维修工单",
			},
		}
		for _, item := range tasks {
			var exist T43IotOfflineTask
			if tx.Where("task_code = ?", item.TaskCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
