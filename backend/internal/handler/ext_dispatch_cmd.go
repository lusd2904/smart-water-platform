package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const dispatchCmdAuditAction = "调度命令事件"
const dispatchCmdAckTopicFilter = "sw/v1/+/+/+/command/ack"

var dispatchCmdToken = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

type dispatchCommand struct {
	Remark         string         `json:"remark,omitempty"`
	CommandID      string         `json:"commandId"`
	OrderID        string         `json:"orderId"`
	Source         string         `json:"source"`
	PlantID        uint           `json:"plantId"`
	TargetType     string         `json:"targetType"`
	TargetID       uint           `json:"targetId"`
	TargetName     string         `json:"targetName"`
	DeviceCode     string         `json:"deviceCode"`
	DeviceName     string         `json:"deviceName"`
	ProductKey     string         `json:"productKey"`
	PointCode      string         `json:"pointCode"`
	Action         string         `json:"action"`
	Parameters     map[string]any `json:"parameters"`
	IssuedBy       string         `json:"issuedBy"`
	IssuedAt       *time.Time     `json:"issuedAt,omitempty"`
	AckAt          *time.Time     `json:"ackAt,omitempty"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	TimeoutSeconds int            `json:"timeoutSeconds"`
	DeadlineAt     *time.Time     `json:"deadlineAt,omitempty"`
	Status         string         `json:"status"`
	AckSource      string         `json:"ackSource,omitempty"`
	Result         string         `json:"result,omitempty"`
	actor          dispatchCmdActor
}

type dispatchCmdActor struct {
	UserID   uint   `json:"userId"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	OrgPath  string `json:"orgPath"`
	OrgName  string `json:"orgName"`
	IP       string `json:"ip"`
}

type dispatchCmdAuditEnvelope struct {
	Event    string           `json:"event"`
	Source   string           `json:"source"`
	Occurred time.Time        `json:"occurredAt"`
	Note     string           `json:"note,omitempty"`
	Command  dispatchCommand  `json:"command"`
	Actor    dispatchCmdActor `json:"actor"`
}

type dispatchCmdTimelineEvent struct {
	Event     string    `json:"event"`
	Status    string    `json:"status"`
	Source    string    `json:"source"`
	Label     string    `json:"label"`
	At        time.Time `json:"at"`
	Note      string    `json:"note,omitempty"`
	CommandID string    `json:"commandId,omitempty"`
}

type dispatchCmdOrder struct {
	Source, Code, TargetType, TargetName, Command, Status, Issuer string
	ID, PlantID, TargetID                                         uint
	CreatedAt                                                     time.Time
}

type dispatchCmdRequest struct {
	Remark         string         `json:"remark"`
	PointCode      string         `json:"pointCode"`
	Action         string         `json:"action"`
	Parameters     map[string]any `json:"parameters"`
	TimeoutSeconds int            `json:"timeoutSeconds"`
}

var dispatchCmdState = struct {
	sync.Mutex
	commands    map[string]dispatchCommand
	byOrder     map[string]string
	client      mqtt.Client
	t29cmdReady bool
}{commands: map[string]dispatchCommand{}, byOrder: map[string]string{}}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.dispatchCmdRegister(a)
	})
}

// DispatchCommandRecord 持久化调度命令当前状态与上下文，避免进程重启丢失命令与回执时间线。
type DispatchCommandRecord struct {
	ID             uint   `gorm:"primaryKey"`
	CommandID      string `gorm:"size:64;uniqueIndex"`
	OrderID        string `gorm:"size:64;index"`
	Source         string `gorm:"size:32"`
	PlantID        uint   `gorm:"index"`
	TargetType     string `gorm:"size:32"`
	TargetID       uint
	TargetName     string `gorm:"size:128"`
	DeviceCode     string `gorm:"size:64"`
	DeviceName     string `gorm:"size:128"`
	ProductKey     string `gorm:"size:64"`
	PointCode      string `gorm:"size:64"`
	Action         string `gorm:"size:64"`
	ParametersJSON string `gorm:"type:text"`
	IssuedBy       string `gorm:"size:64"`
	IssuedAt       *time.Time
	AckAt          *time.Time
	DeadlineAt     *time.Time
	Status         string `gorm:"size:32;index"`
	AckSource      string `gorm:"size:32"`
	Result         string `gorm:"type:text"`
	Remark         string `gorm:"type:text"`
	ActorJSON      string `gorm:"type:text"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (DispatchCommandRecord) TableName() string { return "dispatch_commands" }

func dispatchCmdToRecord(cmd dispatchCommand) DispatchCommandRecord {
	paramBytes, err := json.Marshal(cmd.Parameters)
	if err != nil || string(paramBytes) == "null" {
		paramBytes = []byte("{}")
	}
	actorBytes, err := json.Marshal(cmd.actor)
	if err != nil {
		actorBytes = []byte("{}")
	}
	updatedAt := cmd.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	return DispatchCommandRecord{
		CommandID:      cmd.CommandID,
		OrderID:        cmd.OrderID,
		Source:         cmd.Source,
		PlantID:        cmd.PlantID,
		TargetType:     cmd.TargetType,
		TargetID:       cmd.TargetID,
		TargetName:     cmd.TargetName,
		DeviceCode:     cmd.DeviceCode,
		DeviceName:     cmd.DeviceName,
		ProductKey:     cmd.ProductKey,
		PointCode:      cmd.PointCode,
		Action:         cmd.Action,
		ParametersJSON: string(paramBytes),
		IssuedBy:       cmd.IssuedBy,
		IssuedAt:       cmd.IssuedAt,
		AckAt:          cmd.AckAt,
		DeadlineAt:     cmd.DeadlineAt,
		Status:         cmd.Status,
		AckSource:      cmd.AckSource,
		Result:         cmd.Result,
		Remark:         cmd.Remark,
		ActorJSON:      string(actorBytes),
		UpdatedAt:      updatedAt,
	}
}

func dispatchCmdFromRecord(rec DispatchCommandRecord) dispatchCommand {
	params := map[string]any{}
	if strings.TrimSpace(rec.ParametersJSON) != "" {
		_ = json.Unmarshal([]byte(rec.ParametersJSON), &params)
	}
	var actor dispatchCmdActor
	if strings.TrimSpace(rec.ActorJSON) != "" {
		_ = json.Unmarshal([]byte(rec.ActorJSON), &actor)
	}
	timeoutSec := 0
	if rec.IssuedAt != nil && rec.DeadlineAt != nil {
		if d := int(rec.DeadlineAt.Sub(*rec.IssuedAt).Seconds()); d > 0 {
			timeoutSec = d
		}
	}
	return dispatchCommand{
		Remark:         rec.Remark,
		CommandID:      rec.CommandID,
		OrderID:        rec.OrderID,
		Source:         rec.Source,
		PlantID:        rec.PlantID,
		TargetType:     rec.TargetType,
		TargetID:       rec.TargetID,
		TargetName:     rec.TargetName,
		DeviceCode:     rec.DeviceCode,
		DeviceName:     rec.DeviceName,
		ProductKey:     rec.ProductKey,
		PointCode:      rec.PointCode,
		Action:         rec.Action,
		Parameters:     params,
		IssuedBy:       rec.IssuedBy,
		IssuedAt:       rec.IssuedAt,
		AckAt:          rec.AckAt,
		UpdatedAt:      rec.UpdatedAt,
		TimeoutSeconds: timeoutSec,
		DeadlineAt:     rec.DeadlineAt,
		Status:         rec.Status,
		AckSource:      rec.AckSource,
		Result:         rec.Result,
		actor:          actor,
	}
}

func dispatchCmdPersist(db *gorm.DB, cmd dispatchCommand) error {
	if db == nil || cmd.CommandID == "" || !db.Migrator().HasTable(&DispatchCommandRecord{}) {
		return nil
	}
	rec := dispatchCmdToRecord(cmd)
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "command_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"order_id", "source", "plant_id", "target_type", "target_id", "target_name",
			"device_code", "device_name", "product_key", "point_code", "action",
			"parameters_json", "issued_by", "issued_at", "ack_at", "deadline_at",
			"status", "ack_source", "result", "remark", "actor_json", "updated_at",
		}),
	}).Create(&rec).Error
}

func dispatchCmdLoadPersisted(db *gorm.DB, commandID string) (dispatchCommand, bool) {
	if db == nil || commandID == "" || !db.Migrator().HasTable(&DispatchCommandRecord{}) {
		return dispatchCommand{}, false
	}
	var rec DispatchCommandRecord
	if err := db.Where("command_id = ?", commandID).Limit(1).Take(&rec).Error; err != nil {
		return dispatchCommand{}, false
	}
	return dispatchCmdFromRecord(rec), true
}

func dispatchCmdLoadOrderPersisted(db *gorm.DB, orderID string) (dispatchCommand, bool) {
	if db == nil || orderID == "" || !db.Migrator().HasTable(&DispatchCommandRecord{}) {
		return dispatchCommand{}, false
	}
	var rec DispatchCommandRecord
	if err := db.Where("order_id = ?", orderID).Order("updated_at desc, id desc").Limit(1).Take(&rec).Error; err != nil {
		return dispatchCommand{}, false
	}
	return dispatchCmdFromRecord(rec), true
}

func (h *H) dispatchCmdRegister(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&DispatchCommandRecord{}); err != nil {
			log.Printf("[dispatch] 调度命令持久化表初始化失败: %v", err)
		}
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/order", bizMenuGuard("order"))
	bizR(g, http.MethodGet, "/dispatch/command-channel", "调度命令通道状态", h.t29cmdChannel)
	bizR(g, http.MethodGet, "/dispatch/:source/:id/commands", "调度命令时间线", h.dispatchCmdTimeline)
	bizR(g, http.MethodPost, "/dispatch/:source/:id/command", "调度命令下发", h.dispatchCmdIssue)
}

func dispatchCmdStart(h *H) {
	if h == nil || h.DB == nil || dispatchCmdSimulated() || os.Getenv("SW_DISPATCH_CMD_ENABLE") != "true" {
		return
	}
	rawURL := strings.TrimSpace(os.Getenv("SW_IOT_MQTT_URL"))
	if rawURL == "" {
		log.Printf("[dispatch] SW_IOT_MQTT_URL 为空，命令通道未启动")
		return
	}
	opts := mqtt.NewClientOptions().AddBroker(rawURL)
	opts.SetClientID(fmt.Sprintf("sw-platform-dispatch-%d", os.Getpid()))
	opts.SetAutoReconnect(true)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)
	opts.SetConnectTimeout(10 * time.Second)
	opts.SetKeepAlive(30 * time.Second)
	opts.SetOrderMatters(false)
	opts.SetCleanSession(true)
	user := os.Getenv("SW_IOT_MQTT_USER")
	pass := os.Getenv("SW_IOT_MQTT_PASSWORD")
	if pass == "" {
		pass = os.Getenv("SW_IOT_MQTT_PASS")
	}
	if user != "" {
		opts.SetUsername(user)
		opts.SetPassword(pass)
	}
	opts.SetOnConnectHandler(func(client mqtt.Client) {
		dispatchCmdState.Lock()
		dispatchCmdState.t29cmdReady = false
		dispatchCmdState.Unlock()
		tok := client.Subscribe(dispatchCmdAckTopicFilter, 1, func(_ mqtt.Client, msg mqtt.Message) {
			dispatchCmdHandleAck(h, msg.Topic(), msg.Payload())
		})
		go func() {
			tok.Wait()
			if err := tok.Error(); err != nil {
				log.Printf("[dispatch] ACK 订阅失败: %v", err)
			} else {
				dispatchCmdState.Lock()
				if dispatchCmdState.client == client {
					dispatchCmdState.t29cmdReady = true
				}
				dispatchCmdState.Unlock()
			}
		}()
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		dispatchCmdState.Lock()
		dispatchCmdState.t29cmdReady = false
		dispatchCmdState.Unlock()
		log.Printf("[dispatch] MQTT 断开: %v", err)
	})
	client := mqtt.NewClient(opts)
	dispatchCmdState.Lock()
	dispatchCmdState.client = client
	dispatchCmdState.Unlock()
	tok := client.Connect()
	go func() {
		tok.Wait()
		if err := tok.Error(); err != nil {
			log.Printf("[dispatch] MQTT 连接失败: %v", err)
		}
	}()
	RegisterShutdown(func() { client.Disconnect(250) })
}

func dispatchCmdIsProdEnv() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("SW_ENV")))
	return env == "prod" || env == "production"
}

func dispatchCmdSimulated() bool {
	if dispatchCmdIsProdEnv() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("SW_DISPATCH_CMD_SIMULATE")), "true")
}

func t29cmdChannelStatus() (bool, bool) {
	if dispatchCmdSimulated() {
		return true, true
	}
	if strings.TrimSpace(os.Getenv("SW_DISPATCH_CMD_ENABLE")) != "true" {
		return false, false
	}
	dispatchCmdState.Lock()
	client := dispatchCmdState.client
	ready := dispatchCmdState.t29cmdReady
	dispatchCmdState.Unlock()
	return client != nil && client.IsConnected() && ready, false
}

func (h *H) t29cmdChannel(c *gin.Context) {
	available, simulated := t29cmdChannelStatus()
	resp.OK(c, gin.H{"available": available, "simulated": simulated})
}

func (h *H) dispatchCmdIssue(c *gin.Context) {
	if !bizCheckBtn(c, "order.dispatch.exec") {
		return
	}
	if dispatchCmdIsProdEnv() && strings.EqualFold(strings.TrimSpace(os.Getenv("SW_DISPATCH_CMD_SIMULATE")), "true") {
		log.Printf("[dispatch] 安全警告：生产环境（SW_ENV=%s）配置了 SW_DISPATCH_CMD_SIMULATE=true，已强制禁用模拟 ACK", strings.TrimSpace(os.Getenv("SW_ENV")))
	}
	var in dispatchCmdRequest
	if c.ShouldBindJSON(&in) != nil || !dispatchCmdToken.MatchString(strings.TrimSpace(in.PointCode)) {
		resp.Fail(c, http.StatusBadRequest, "需提供有效的设备控制点代码")
		return
	}
	in.Remark = strings.TrimSpace(in.Remark)
	if len([]rune(in.Remark)) > 500 {
		resp.Fail(c, 400, "下达备注最多 500 字")
		return
	}
	in.PointCode = strings.TrimSpace(in.PointCode)
	in.Action = strings.TrimSpace(in.Action)
	if in.Action == "" {
		in.Action = "dispatch"
	}
	if !dispatchCmdToken.MatchString(in.Action) {
		resp.Fail(c, http.StatusBadRequest, "动作代码格式无效")
		return
	}
	if in.Parameters == nil {
		in.Parameters = map[string]any{}
	}
	paramBytes, err := json.Marshal(in.Parameters)
	if err != nil || len(paramBytes) > 4096 {
		resp.Fail(c, http.StatusBadRequest, "命令参数无效或超过 4 KB")
		return
	}
	if available, _ := t29cmdChannelStatus(); !available {
		resp.Fail(c, http.StatusServiceUnavailable, "调度命令通道未启用")
		return
	}
	order, err := dispatchCmdLoadOrder(h, c.Param("source"), c.Param("id"), mw.Get(c).PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusNotFound, "调度指令不存在或无权访问")
		return
	}
	if order.Status != "draft" {
		resp.Fail(c, http.StatusConflict, "仅草稿调度指令可下发")
		return
	}
	device, err := dispatchCmdResolveDevice(h, order, dispatchCmdSimulated())
	if err != nil {
		resp.Fail(c, http.StatusConflict, err.Error())
		return
	}
	if in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = dispatchCmdDefaultTimeout()
	}
	if in.TimeoutSeconds < 1 || in.TimeoutSeconds > 3600 {
		resp.Fail(c, http.StatusBadRequest, "超时时长须为 1–3600 秒")
		return
	}
	if !h.DB.Migrator().HasTable(&BizAuditLog{}) {
		resp.Fail(c, http.StatusServiceUnavailable, "审计事件表不可用，未下发命令")
		return
	}
	cmdID, err := dispatchCmdID()
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "无法生成命令编号")
		return
	}
	now := time.Now()
	deadline := now.Add(time.Duration(in.TimeoutSeconds) * time.Second)
	bctx := bizGet(c)
	cmd := dispatchCommand{
		CommandID: cmdID, OrderID: order.Source + ":" + strconv.FormatUint(uint64(order.ID), 10), Source: order.Source,
		PlantID: order.PlantID, TargetType: order.TargetType, TargetID: order.TargetID, TargetName: order.TargetName,
		DeviceCode: device.IotCode, DeviceName: device.Name, ProductKey: device.ProductKey, PointCode: in.PointCode,
		Action: in.Action, Parameters: in.Parameters, IssuedBy: bctx.User.Name, IssuedAt: &now, UpdatedAt: now,
		Remark: in.Remark, TimeoutSeconds: in.TimeoutSeconds, DeadlineAt: &deadline, Status: "drafted",
		actor: dispatchCmdActor{UserID: bctx.sc.UserID, Username: bctx.User.Username, Name: bctx.User.Name, Role: bctx.sc.Role, OrgPath: bctx.sc.Org.Path, OrgName: bctx.sc.Org.Name, IP: c.ClientIP()},
	}
	if !dispatchCmdTransition(&cmd, "issued", "manual", now, "用户确认下发") {
		resp.Fail(c, http.StatusConflict, "命令状态不可下发")
		return
	}
	if err := dispatchCmdSave(h, cmd, "issued", "manual", "用户确认下发", now); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "下发审计记录失败，未发布设备命令")
		return
	}
	dispatchCmdPut(cmd)
	if dispatchCmdSimulated() {
		dispatchCmdSimulate(h, cmdID)
	} else if err := dispatchCmdPublish(cmd); err != nil {
		dispatchCmdApply(h, cmdID, "rejected", "system", err.Error(), time.Now())
		resp.Fail(c, http.StatusBadGateway, "设备命令下发失败："+err.Error())
		return
	}
	resp.OK(c, gin.H{"command": dispatchCmdGet(cmdID), "simulated": dispatchCmdSimulated()})
}

func dispatchCmdDefaultTimeout() int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SW_DISPATCH_CMD_TIMEOUT_SECONDS")))
	if err != nil || n < 1 || n > 3600 {
		return 30
	}
	return n
}

func dispatchCmdID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "dc-" + hex.EncodeToString(b), nil
}

func dispatchCmdLoadOrder(h *H, source, rawID string, plantIDs []uint) (dispatchCmdOrder, error) {
	id64, err := strconv.ParseUint(rawID, 10, 32)
	if err != nil || id64 == 0 {
		return dispatchCmdOrder{}, errors.New("invalid order id")
	}
	id := uint(id64)
	switch source {
	case "supply":
		var row SupDispatchOrder
		if h.DB.Where("id = ? AND plant_id IN ?", id, plantIDs).Limit(1).Find(&row); row.ID == 0 {
			return dispatchCmdOrder{}, gormRecordNotFound()
		}
		return dispatchCmdOrder{Source: source, ID: row.ID, Code: row.Code, PlantID: row.PlantID, TargetType: row.TargetType, TargetID: row.TargetID, TargetName: row.TargetName, Command: row.Command, Status: row.Status, Issuer: row.Issuer, CreatedAt: row.CreatedAt}, nil
	case "drainage":
		var row DrDispatchOrder
		if h.DB.Where("id = ? AND plant_id IN ?", id, plantIDs).Limit(1).Find(&row); row.ID == 0 {
			return dispatchCmdOrder{}, gormRecordNotFound()
		}
		return dispatchCmdOrder{Source: source, ID: row.ID, Code: row.Code, PlantID: row.PlantID, TargetType: row.TargetType, TargetID: row.TargetID, TargetName: row.TargetName, Command: row.Command, Status: row.Status, Issuer: row.Issuer, CreatedAt: row.CreatedAt}, nil
	default:
		return dispatchCmdOrder{}, errors.New("invalid source")
	}
}

func gormRecordNotFound() error { return errors.New("order not found") }

func dispatchCmdResolveDevice(h *H, order dispatchCmdOrder, simulated bool) (IotDevice, error) {
	if h.DB.Migrator().HasTable(&IotDevice{}) {
		var devices []IotDevice
		if err := h.DB.Where("plant_id = ? AND target_type = ? AND target_id = ?", order.PlantID, order.TargetType, order.TargetID).Order("id").Find(&devices).Error; err != nil {
			return IotDevice{}, err
		}
		if len(devices) == 1 {
			if !dispatchCmdToken.MatchString(devices[0].IotCode) || !dispatchCmdToken.MatchString(devices[0].ProductKey) {
				return IotDevice{}, errors.New("设备 MQTT 标识格式无效")
			}
			return devices[0], nil
		}
		if len(devices) > 1 && !simulated {
			return IotDevice{}, errors.New("目标映射到多台设备，需先明确设备映射")
		}
	}
	if simulated {
		return IotDevice{IotCode: fmt.Sprintf("SIM-P%02d-%s-%d", order.PlantID, order.TargetType, order.TargetID), Name: "模拟设备", ProductKey: "dispatch", PlantID: order.PlantID, TargetType: order.TargetType, TargetID: order.TargetID}, nil
	}
	return IotDevice{}, errors.New("未找到与调度对象精确匹配的 iot_device 设备映射")
}

func dispatchCmdTransition(cmd *dispatchCommand, to, source string, at time.Time, note string) bool {
	allowed := map[string][]string{
		"drafted":   {"issued", "rejected"},
		"issued":    {"acked", "rejected", "timeout"},
		"acked":     {"executing", "done", "rejected", "timeout"},
		"executing": {"done", "rejected", "timeout"},
	}
	for _, next := range allowed[cmd.Status] {
		if next != to {
			continue
		}
		cmd.Status, cmd.AckSource, cmd.Result, cmd.UpdatedAt = to, source, note, at
		if to == "acked" {
			t := at
			cmd.AckAt = &t
		}
		return true
	}
	return false
}

func dispatchCmdPut(cmd dispatchCommand) {
	dispatchCmdState.Lock()
	dispatchCmdState.commands[cmd.CommandID] = cmd
	dispatchCmdState.byOrder[cmd.OrderID] = cmd.CommandID
	dispatchCmdState.Unlock()
}

func dispatchCmdGet(id string) dispatchCommand {
	dispatchCmdState.Lock()
	defer dispatchCmdState.Unlock()
	return dispatchCmdState.commands[id]
}

func dispatchCmdMarkOrderIssued(h *H, order dispatchCmdOrder, username string) error {
	switch order.Source {
	case "supply":
		var row SupDispatchOrder
		if h.DB.Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, "draft").Limit(1).Find(&row); row.ID == 0 {
			return errors.New("调度单状态已变化，请刷新")
		}
		return h.supDispApply(&row, "issued", supDispFlow[row.Status]["issued"], username)
	case "drainage":
		r := h.DB.Model(&DrDispatchOrder{}).Where("id = ? AND plant_id = ? AND status = ?", order.ID, order.PlantID, "draft").Updates(map[string]any{"status": "issued", "updated_at": time.Now()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return errors.New("调度单状态已变化，请刷新")
		}
		return nil
	default:
		return errors.New("无效的调度单来源")
	}
}

func dispatchCmdPublish(cmd dispatchCommand) error {
	if iotPlatformBaseURL() != "" && !dispatchCmdSimulated() {
		if err := iotPlatformPublishCommand(cmd); err == nil {
			return nil
		} else {
			log.Printf("[dispatch] Rust 物联网平台命令下发失败（command_id=%s），平滑回落本地 MQTT: %v", cmd.CommandID, err)
		}
	}
	dispatchCmdState.Lock()
	client := dispatchCmdState.client
	dispatchCmdState.Unlock()
	if client == nil || !client.IsConnected() {
		return errors.New("MQTT 命令通道断开")
	}
	topic := fmt.Sprintf("sw/v1/%s/%s/%s/command", iotPlantCode(cmd.PlantID), cmd.ProductKey, cmd.DeviceCode)
	body, err := json.Marshal(map[string]any{
		"command_id": cmd.CommandID, "order_id": cmd.OrderID,
		"target": map[string]any{"plant_id": cmd.PlantID, "type": cmd.TargetType, "id": cmd.TargetID, "name": cmd.TargetName, "device_code": cmd.DeviceCode, "point_code": cmd.PointCode},
		"action": cmd.Action, "parameters": cmd.Parameters, "issued_by": cmd.IssuedBy,
		"issued_at": cmd.IssuedAt, "timeout_seconds": cmd.TimeoutSeconds,
	})
	if err != nil {
		return err
	}
	tok := client.Publish(topic, 1, false, body)
	if !tok.WaitTimeout(5 * time.Second) {
		return errors.New("MQTT 发布超时")
	}
	return tok.Error()
}

func dispatchCmdSimulate(h *H, id string) {
	time.AfterFunc(300*time.Millisecond, func() { dispatchCmdApply(h, id, "acked", "simulated", "演示模式模拟 ACK", time.Now()) })
	time.AfterFunc(700*time.Millisecond, func() { dispatchCmdApply(h, id, "executing", "simulated", "演示模式模拟执行", time.Now()) })
	time.AfterFunc(1200*time.Millisecond, func() { dispatchCmdApply(h, id, "done", "simulated", "演示模式模拟完成", time.Now()) })
}

func dispatchCmdSave(h *H, cmd dispatchCommand, event, source, note string, at time.Time) error {
	envelope := dispatchCmdAuditEnvelope{Event: event, Source: source, Occurred: at, Note: note, Command: cmd, Actor: cmd.actor}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	body, err := json.Marshal(bizMask(parsed))
	if err != nil {
		return err
	}
	parts := strings.SplitN(cmd.OrderID, ":", 2)
	path := "/internal/dispatch-command/ack"
	if len(parts) == 2 {
		path = fmt.Sprintf("/api/biz/order/dispatch/%s/%s/command", parts[0], parts[1])
	}
	if event != "issued" {
		path = "/internal/dispatch-command/ack"
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		scoped := *h
		scoped.DB = tx
		audit := BizAuditLog{TS: at, UserID: cmd.actor.UserID, Username: cmd.actor.Username, Name: cmd.actor.Name, Role: cmd.actor.Role,
			OrgPath: cmd.actor.OrgPath, OrgName: cmd.actor.OrgName, Method: "EVENT", Path: path, Action: dispatchCmdAuditAction, Status: http.StatusOK, IP: cmd.actor.IP, Body: string(body)}
		if err := tx.Create(&audit).Error; err != nil {
			return err
		}
		if len(parts) != 2 {
			return errors.New("invalid command order")
		}
		orderID, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil || orderID == 0 {
			return errors.New("invalid command order")
		}
		if event == "issued" {
			order, err := dispatchCmdLoadOrder(&scoped, cmd.Source, parts[1], []uint{cmd.PlantID})
			if err != nil {
				return err
			}
			if err := dispatchCmdMarkOrderIssued(&scoped, order, cmd.IssuedBy); err != nil {
				return err
			}
		} else if event == "executing" || event == "done" || event == "rejected" {
			if err := dispatchCmdWritebackOrder(&scoped, cmd, event, source, at); err != nil {
				return err
			}
		}
		key := cmd.CommandID + ":" + event
		reason := ""
		if event == "rejected" {
			reason = note
		}
		if err := dispatchCmdPersist(tx, cmd); err != nil {
			return err
		}
		return t29cmdAppendDispatchReviewEvent(tx, t29cmdDispatchReviewEvent{PlantID: cmd.PlantID, Source: cmd.Source, OrderID: uint(orderID), CommandID: cmd.CommandID, EventKey: &key,
			Event: event, Status: cmd.Status, EventSource: source, ActorID: cmd.actor.UserID, ActorName: cmd.IssuedBy, Note: note, Remark: cmd.Remark, Reason: reason, OccurredAt: at})
	})
}

func dispatchCmdEventsForOrder(h *H, orderID string) ([]dispatchCmdTimelineEvent, dispatchCommand, bool) {
	var rows []BizAuditLog
	pattern := "%\"orderId\":\"" + orderID + "\"%"
	h.DB.Where("action = ? AND body LIKE ?", dispatchCmdAuditAction, pattern).Order("ts asc, id asc").Limit(2000).Find(&rows)
	events := make([]dispatchCmdTimelineEvent, 0, len(rows))
	var latest dispatchCommand
	found := false
	for _, row := range rows {
		var envelope dispatchCmdAuditEnvelope
		if json.Unmarshal([]byte(row.Body), &envelope) != nil || envelope.Command.OrderID != orderID {
			continue
		}
		cmd := envelope.Command
		cmd.actor = envelope.Actor
		latest, found = cmd, true
		events = append(events, dispatchCmdTimelineEvent{Event: envelope.Event, Status: cmd.Status, Source: envelope.Source,
			Label: dispatchCmdEventLabel(envelope.Event, envelope.Source), At: envelope.Occurred, Note: envelope.Note, CommandID: cmd.CommandID})
	}
	return events, latest, found
}

func dispatchCmdEventLabel(event, source string) string {
	if source == "simulated" {
		return "模拟回执"
	}
	if source == "device" {
		return "设备回执"
	}
	switch event {
	case "issued":
		return "人工下发"
	case "manual_status":
		return "人工确认"
	case "timeout":
		return "超时判定"
	case "rejected":
		return "命令驳回"
	default:
		return "调度命令"
	}
}

func dispatchCmdApply(h *H, id, status, source, note string, at time.Time) {
	t29cmdTransitionMu.Lock()
	defer t29cmdTransitionMu.Unlock()
	cmd := dispatchCmdGet(id)
	if cmd.CommandID == "" {
		if persisted, ok := dispatchCmdLoadPersisted(h.DB, id); ok {
			cmd = persisted
			dispatchCmdPut(cmd)
		}
	}
	var rows []BizAuditLog
	h.DB.Where("action = ? AND body LIKE ?", dispatchCmdAuditAction, "%\"commandId\":\""+id+"\"%").Order("id desc").Limit(20).Find(&rows)
	for _, row := range rows {
		var envelope dispatchCmdAuditEnvelope
		if json.Unmarshal([]byte(row.Body), &envelope) == nil && envelope.Command.CommandID == id {
			if cmd.CommandID == "" || !envelope.Command.UpdatedAt.Before(cmd.UpdatedAt) {
				cmd = envelope.Command
				cmd.actor = envelope.Actor
			}
			break
		}
	}
	if cmd.CommandID == "" || at.Before(cmd.UpdatedAt) {
		return
	}
	if cmd.DeadlineAt != nil && at.After(*cmd.DeadlineAt) && (cmd.Status == "issued" || cmd.Status == "acked" || cmd.Status == "executing") {
		status, source, note, at = "timeout", "system", "超过命令超时时长，未在期限内完成", *cmd.DeadlineAt
	}
	if !dispatchCmdTransition(&cmd, status, source, at, note) {
		return
	}
	if err := dispatchCmdSave(h, cmd, status, source, note, at); err != nil {
		log.Printf("[dispatch] 命令事件保存失败 command_id=%s: %v", id, err)
		return
	}
	dispatchCmdPut(cmd)
}

func dispatchCmdWritebackOrder(h *H, cmd dispatchCommand, status, source string, at time.Time) error {
	orderID, err := strconv.ParseUint(strings.TrimPrefix(cmd.OrderID, cmd.Source+":"), 10, 32)
	if err != nil {
		return err
	}
	to := status
	if cmd.Source == "supply" {
		var row SupDispatchOrder
		if err := h.DB.Where("id = ? AND plant_id = ?", uint(orderID), cmd.PlantID).Limit(1).Find(&row).Error; err != nil {
			return err
		}
		if row.ID == 0 {
			return errors.New("供水调度单不存在")
		}
		if status == "rejected" {
			r := h.DB.Model(&SupDispatchOrder{}).Where("id = ? AND plant_id = ? AND status IN ?", row.ID, cmd.PlantID, []string{"issued", "executing"}).Updates(map[string]any{"status": "rejected", "updated_at": at})
			return r.Error
		}
		if row.Status == to {
			return nil
		}
		if status == "done" && row.Status == "issued" {
			return h.DB.Model(&row).Where("status = ?", "issued").Updates(map[string]any{"status": "done", "executor": dispatchCmdEventLabel("done", source), "updated_at": at}).Error
		}
		cap, ok := supDispFlow[row.Status][to]
		if !ok {
			return nil
		}
		name := "设备回执"
		if source == "simulated" {
			name = "模拟回执"
		}
		return h.supDispApply(&row, to, cap, name)
	}
	if cmd.Source == "drainage" {
		var row DrDispatchOrder
		if err := h.DB.Where("id = ? AND plant_id = ?", uint(orderID), cmd.PlantID).Limit(1).Find(&row).Error; err != nil {
			return err
		}
		if row.ID == 0 {
			return errors.New("排水调度单不存在")
		}
		if row.Status == to {
			return nil
		}
		if status == "rejected" {
			r := h.DB.Model(&DrDispatchOrder{}).Where("id = ? AND plant_id = ? AND status IN ?", row.ID, cmd.PlantID, []string{"issued", "executing"}).Updates(map[string]any{"status": to, "updated_at": at})
			return r.Error
		}
		valid := status == "done" && row.Status == "issued"
		for _, next := range drDispFlow[row.Status] {
			valid = valid || next == to
		}
		if !valid {
			return nil
		}
		r := h.DB.Model(&DrDispatchOrder{}).Where("id = ? AND plant_id = ? AND status = ?", row.ID, cmd.PlantID, row.Status).Updates(map[string]any{"status": to, "updated_at": at})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return errors.New("排水调度单状态已变化")
		}
		return nil
	}
	return errors.New("未知调度单来源")
}

func (h *H) dispatchCmdTimeline(c *gin.Context) {
	order, err := dispatchCmdLoadOrder(h, c.Param("source"), c.Param("id"), mw.Get(c).PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusNotFound, "调度指令不存在或无权访问")
		return
	}
	orderID := order.Source + ":" + strconv.FormatUint(uint64(order.ID), 10)
	events, latest, found := dispatchCmdEventsForOrder(h, orderID)
	if currentID := dispatchCmdOrderCommand(orderID); currentID != "" {
		current := dispatchCmdGet(currentID)
		if current.CommandID != "" && (!found || current.UpdatedAt.After(latest.UpdatedAt) || current.Status == "drafted") {
			latest, found = current, true
		}
	}
	if persisted, ok := dispatchCmdLoadOrderPersisted(h.DB, orderID); ok {
		if !found || persisted.UpdatedAt.After(latest.UpdatedAt) || latest.Status == "drafted" {
			latest, found = persisted, true
			dispatchCmdPut(persisted)
		}
	}
	if !found {
		id, idErr := dispatchCmdID()
		if idErr != nil {
			resp.Fail(c, http.StatusInternalServerError, "无法生成命令草稿编号")
			return
		}
		latest = dispatchCommand{CommandID: id, OrderID: orderID, Source: order.Source, PlantID: order.PlantID, TargetType: order.TargetType, TargetID: order.TargetID,
			TargetName: order.TargetName, Action: "dispatch", Parameters: map[string]any{"commandText": order.Command}, IssuedBy: order.Issuer, UpdatedAt: order.CreatedAt, Status: "drafted"}
		dispatchCmdPut(latest)
	}
	if len(events) == 0 && latest.Status != "" && latest.Status != "drafted" {
		if latest.IssuedAt != nil {
			events = append(events, dispatchCmdTimelineEvent{Event: "issued", Status: "issued", Source: "manual", Label: dispatchCmdEventLabel("issued", "manual"), At: *latest.IssuedAt, Note: latest.Remark, CommandID: latest.CommandID})
		}
		if latest.AckAt != nil && latest.Status != "issued" {
			events = append(events, dispatchCmdTimelineEvent{Event: "acked", Status: "acked", Source: latest.AckSource, Label: dispatchCmdEventLabel("acked", latest.AckSource), At: *latest.AckAt, CommandID: latest.CommandID})
		}
		if latest.Status != "issued" && latest.Status != "acked" {
			events = append(events, dispatchCmdTimelineEvent{Event: latest.Status, Status: latest.Status, Source: latest.AckSource, Label: dispatchCmdEventLabel(latest.Status, latest.AckSource), At: latest.UpdatedAt, Note: latest.Result, CommandID: latest.CommandID})
		}
	}
	if len(events) == 0 || events[0].Event != "drafted" {
		events = append([]dispatchCmdTimelineEvent{{Event: "drafted", Status: "drafted", Source: "manual", Label: "人工起草", At: order.CreatedAt, CommandID: latest.CommandID}}, events...)
	}
	if latest.DeadlineAt != nil && time.Now().After(*latest.DeadlineAt) && (latest.Status == "issued" || latest.Status == "acked" || latest.Status == "executing") {
		dispatchCmdApply(h, latest.CommandID, "timeout", "system", "超过命令超时时长，未在期限内完成", time.Now())
		events, latest, found = dispatchCmdEventsForOrder(h, orderID)
		if !found {
			resp.Fail(c, 500, "命令记录读取失败")
			return
		}
		events = append([]dispatchCmdTimelineEvent{{Event: "drafted", Status: "drafted", Source: "manual", Label: "人工起草", At: order.CreatedAt, CommandID: latest.CommandID}}, events...)
	}
	manualCount := 0
	for _, event := range t29cmdReviewEvents(h.DB, order.Source, order.ID, order.PlantID) {
		if event.Event != "manual_status" {
			continue
		}
		manualCount++
		note := event.Reason
		if note == "" {
			note = event.Remark
		}
		if note == "" {
			note = event.Note
		}
		events = append(events, dispatchCmdTimelineEvent{Event: event.Event, Status: event.Status, Source: "manual", Label: "人工确认 · " + dispatchCmdStatusName(event.Status), At: event.OccurredAt, Note: note})
	}
	if manualCount == 0 {
		manualPath := fmt.Sprintf("/api/biz/order/dispatch/%s/%d/status", order.Source, order.ID)
		var manual []BizAuditLog
		h.DB.Where("method = ? AND path = ? AND status = ?", http.MethodPost, manualPath, http.StatusOK).Order("ts asc,id asc").Limit(200).Find(&manual)
		for _, row := range manual {
			var body struct {
				Status string
				Note   string
				Remark string
				Reason string
			}
			if json.Unmarshal([]byte(row.Body), &body) != nil || body.Status == "" {
				continue
			}
			note := body.Reason
			if note == "" {
				note = body.Remark
			}
			if note == "" {
				note = body.Note
			}
			events = append(events, dispatchCmdTimelineEvent{Event: "manual_status", Status: body.Status, Source: "manual", Label: "人工确认 · " + dispatchCmdStatusName(body.Status), At: row.TS, Note: note})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	available, simulated := t29cmdChannelStatus()
	resp.OK(c, gin.H{"command": latest, "events": events, "simulated": simulated, "available": available, "orderStatus": order.Status})
}

func dispatchCmdHasEvent(events []dispatchCmdTimelineEvent, commandID, eventName string) bool {
	for _, event := range events {
		if event.CommandID == commandID && event.Event == eventName {
			return true
		}
	}
	return false
}

func dispatchCmdOrderCommand(orderID string) string {
	dispatchCmdState.Lock()
	defer dispatchCmdState.Unlock()
	return dispatchCmdState.byOrder[orderID]
}

func dispatchCmdStatusName(status string) string {
	return map[string]string{"draft": "草稿", "issued": "已下达", "acked": "已确认", "executing": "执行中", "done": "已完成", "timeout": "超时", "rejected": "已驳回"}[status]
}

func dispatchCmdHandleAck(h *H, topic string, payload []byte) {
	parts := strings.Split(topic, "/")
	if len(parts) != 7 || parts[0] != "sw" || parts[1] != "v1" || parts[5] != "command" || parts[6] != "ack" {
		return
	}
	var in struct {
		CommandID string `json:"command_id"`
		Status    string `json:"status"`
		Result    string `json:"result"`
		At        string `json:"at"`
	}
	if len(payload) > 8192 || json.Unmarshal(payload, &in) != nil || in.CommandID == "" || len(in.CommandID) > 64 || len([]rune(in.Result)) > 500 {
		return
	}
	cmd := dispatchCmdGet(in.CommandID)
	if cmd.CommandID == "" {
		if persisted, ok := dispatchCmdLoadPersisted(h.DB, in.CommandID); ok {
			cmd = persisted
			dispatchCmdPut(cmd)
		}
	}
	if cmd.CommandID == "" {
		var rows []BizAuditLog
		h.DB.Where("action = ? AND body LIKE ?", dispatchCmdAuditAction, "%\"commandId\":\""+in.CommandID+"\"%").Order("ts desc, id desc").Limit(20).Find(&rows)
		for _, row := range rows {
			var envelope dispatchCmdAuditEnvelope
			if json.Unmarshal([]byte(row.Body), &envelope) == nil && envelope.Command.CommandID == in.CommandID {
				cmd = envelope.Command
				cmd.actor = envelope.Actor
				break
			}
		}
	}
	if cmd.CommandID == "" || iotPlantCode(cmd.PlantID) != parts[2] || cmd.ProductKey != parts[3] || cmd.DeviceCode != parts[4] {
		return
	}
	if in.Status != "acked" && in.Status != "executing" && in.Status != "done" && in.Status != "rejected" {
		return
	}
	at := time.Now()
	if parsed, err := time.Parse(time.RFC3339Nano, in.At); err == nil {
		at = parsed
	}
	if at.After(time.Now().Add(time.Minute)) || (cmd.IssuedAt != nil && at.Before(*cmd.IssuedAt)) {
		return
	}
	dispatchCmdApply(h, in.CommandID, in.Status, "device", in.Result, at)
}
