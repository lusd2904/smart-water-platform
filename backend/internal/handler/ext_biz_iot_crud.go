package handler

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type t29i6DeviceInput struct {
	IotCode    string  `json:"iotCode"`
	Name       string  `json:"name"`
	ProductKey string  `json:"productKey"`
	PlantID    uint    `json:"plantId"`
	TargetType string  `json:"targetType"`
	TargetID   uint    `json:"targetId"`
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
	Battery    bool    `json:"battery"`
	Secret     string  `json:"secret"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29i6Register(a) })
}

func (h *H) t29i6Register(a *gin.RouterGroup) {
	a.Group("/iot").PUT("/products/:key/properties/:code", h.t29i6PropertyUpdate)
	b := a.Group("/biz", t29i6BodyLimit(), h.bizAudit(), h.bizLoad())
	g := b.Group("/iot", bizMenuGuard("iot"), h.t29i6NeedEdit())
	bizR(g, http.MethodGet, "/devices/export", "IoT 设备台账 CSV 导出", bizNeed("iot.bind.edit"), h.t29i6DeviceExport)
	bizR(g, http.MethodPost, "/devices/import", "IoT 设备台账 CSV 导入", bizNeed("iot.bind.edit"), h.t29i6DeviceImport)
	bizR(g, http.MethodPost, "/devices", "IoT 设备注册", bizNeed("iot.bind.edit"), h.t29i6DeviceCreate)
	bizR(g, http.MethodPut, "/devices/:code", "IoT 设备台账编辑", bizNeed("iot.bind.edit"), h.t29i6DeviceUpdate)
	bizR(g, http.MethodDelete, "/devices/:code", "IoT 设备注销", bizNeed("iot.bind.edit"), h.t29i6DeviceDelete)
}

// Bound before bizAudit buffers the body, preventing a truncated CSV from being accepted.
func t29i6BodyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body == nil {
			c.Next()
			return
		}
		const maxBody = 1 << 20
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBody+1))
		if err != nil || len(body) > maxBody {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "单次请求最大 1 MiB")
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		c.Next()
	}
}

func (h *H) t29i6NeedEdit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.iotCanEdit(c) {
			if !c.IsAborted() {
				resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
			}
			return
		}
		c.Next()
	}
}

func t29i6DeviceScope(c *gin.Context) (*mw.Scope, bool) {
	sc, ok := iotMustScope(c)
	if !ok {
		return nil, false
	}
	if len(sc.PlantIDs) == 0 {
		resp.Fail(c, http.StatusForbidden, "当前组织没有可维护厂站")
		return nil, false
	}
	return sc, true
}

func (h *H) t29i6DeviceInScope(sc *mw.Scope, code string) (IotDevice, bool) {
	var dev IotDevice
	if h == nil || h.DB == nil || sc == nil || len(sc.PlantIDs) == 0 || strings.TrimSpace(code) == "" {
		return dev, false
	}
	err := h.DB.Omit("SecretHash").Where("iot_code = ? AND plant_id IN ?", strings.TrimSpace(code), sc.PlantIDs).Take(&dev).Error
	return dev, err == nil
}

func (h *H) t29i6DeviceValidate(sc *mw.Scope, in *t29i6DeviceInput, requireSecret bool) string {
	in.IotCode = strings.TrimSpace(in.IotCode)
	in.Name = strings.TrimSpace(in.Name)
	in.ProductKey = strings.TrimSpace(in.ProductKey)
	in.TargetType = strings.TrimSpace(in.TargetType)
	if in.IotCode == "" || len(in.IotCode) > 40 || !dispatchCmdToken.MatchString(in.IotCode) {
		return "设备码必填且只能包含英文字母、数字、点、下划线、冒号或短横线"
	}
	if in.Name == "" || len([]rune(in.Name)) > 96 {
		return "设备名称必填且不超过 96 个字符"
	}
	if in.ProductKey == "" || len(in.ProductKey) > 32 || !dispatchCmdToken.MatchString(in.ProductKey) {
		return "产品键无效"
	}
	if !t29i6ContainsPlant(sc.PlantIDs, in.PlantID) {
		return "厂站不在当前 PlantIDs 权限范围内"
	}
	if in.TargetType != "" && !dispatchCmdToken.MatchString(in.TargetType) {
		return "目标类型格式无效"
	}
	if len(in.TargetType) > 16 {
		return "目标类型长度不能超过 16 个字符"
	}
	if math.IsNaN(in.Lng) || math.IsInf(in.Lng, 0) || in.Lng < -180 || in.Lng > 180 || math.IsNaN(in.Lat) || math.IsInf(in.Lat, 0) || in.Lat < -90 || in.Lat > 90 {
		return "经纬度超出有效范围"
	}
	var prod IotProduct
	if err := h.DB.Where("key = ?", in.ProductKey).Take(&prod).Error; err != nil {
		return "物模型产品不存在"
	}
	if requireSecret && strings.TrimSpace(in.Secret) == "" {
		return "注册设备需提供设备认证密钥"
	}
	if len(in.Secret) > 256 {
		return "设备认证密钥长度不能超过 256 个字符"
	}
	return ""
}

func t29i6ContainsPlant(ids []uint, id uint) bool {
	for _, item := range ids {
		if item == id {
			return true
		}
	}
	return false
}

func t29i6SecretHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func t29i6StageSecret(code, secret string) (*t29i3StagedKey, string, error) {
	staged, verifier, err := t29i3StageDeviceKey(code, secret)
	if err != nil {
		return nil, "", err
	}
	if verifier != "" {
		return staged, verifier, nil
	}
	return nil, t29i6SecretHash(secret), nil
}

func t29i6NewSecret() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func (h *H) t29i6DeviceCreate(c *gin.Context) {
	sc, ok := t29i6DeviceScope(c)
	if !ok {
		return
	}
	var in t29i6DeviceInput
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是有效 JSON")
		return
	}
	if msg := h.t29i6DeviceValidate(sc, &in, true); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	var count int64
	if err := h.DB.Model(&IotDevice{}).Where("iot_code = ?", in.IotCode).Count(&count).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查设备码失败")
		return
	}
	if count > 0 {
		resp.Fail(c, http.StatusConflict, "设备码已存在")
		return
	}
	staged, secretHash, err := t29i6StageSecret(in.IotCode, in.Secret)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备密钥写入失败")
		return
	}
	defer staged.Rollback()
	dev := IotDevice{IotCode: in.IotCode, Name: in.Name, ProductKey: in.ProductKey, PlantID: in.PlantID, TargetType: in.TargetType, TargetID: in.TargetID, Lng: in.Lng, Lat: in.Lat, Battery: in.Battery, SecretHash: secretHash}
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&dev).Error; err != nil {
			return err
		}
		return staged.Commit()
	}); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备注册失败")
		return
	}
	staged.Finalize()
	resp.OK(c, gin.H{"iotCode": dev.IotCode, "id": dev.ID, "credentialStored": true})
}

func (h *H) t29i6DeviceUpdate(c *gin.Context) {
	sc, ok := t29i6DeviceScope(c)
	if !ok {
		return
	}
	dev, exists := h.t29i6DeviceInScope(sc, c.Param("code"))
	if !exists {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	var in t29i6DeviceInput
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是有效 JSON")
		return
	}
	if in.PlantID != 0 && in.PlantID != dev.PlantID {
		resp.Fail(c, http.StatusBadRequest, "设备注册后不能变更所属厂站")
		return
	}
	in.IotCode, in.PlantID = dev.IotCode, dev.PlantID
	if in.ProductKey == "" {
		in.ProductKey = dev.ProductKey
	}
	if in.ProductKey != dev.ProductKey {
		resp.Fail(c, http.StatusBadRequest, "设备注册后不能变更产品键，请新建设备并重新绑定")
		return
	}
	if msg := h.t29i6DeviceValidate(sc, &in, false); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	updates := map[string]any{"name": in.Name, "target_type": in.TargetType, "target_id": in.TargetID, "lng": in.Lng, "lat": in.Lat, "battery": in.Battery}
	var staged *t29i3StagedKey
	if in.Secret != "" {
		var secretHash string
		var err error
		staged, secretHash, err = t29i6StageSecret(dev.IotCode, in.Secret)
		if err != nil {
			resp.Fail(c, http.StatusInternalServerError, "设备密钥更新失败")
			return
		}
		defer staged.Rollback()
		updates["secret_hash"] = secretHash
	}
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&dev).Updates(updates).Error; err != nil {
			return err
		}
		return staged.Commit()
	}); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备信息保存失败")
		return
	}
	staged.Finalize()
	resp.OK(c, gin.H{"iotCode": dev.IotCode})
}

func (h *H) t29i6DeviceDelete(c *gin.Context) {
	sc, ok := t29i6DeviceScope(c)
	if !ok {
		return
	}
	dev, exists := h.t29i6DeviceInScope(sc, c.Param("code"))
	if !exists {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	var refs int64
	if err := h.DB.Model(&IotBind{}).Where("iot_code = ?", dev.IotCode).Count(&refs).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查设备映射失败")
		return
	}
	if refs > 0 {
		resp.Fail(c, http.StatusConflict, "设备仍有关联映射，请先解除映射")
		return
	}
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("iot_code = ?", dev.IotCode).Delete(&IotShadow{}).Error; err != nil {
			return err
		}
		return tx.Delete(&IotDevice{}, dev.ID).Error
	}); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备注销失败")
		return
	}
	resp.OK(c, gin.H{"iotCode": dev.IotCode})
}

func (h *H) t29i6DeviceExport(c *gin.Context) {
	sc, ok := t29i6DeviceScope(c)
	if !ok {
		return
	}
	var rows []IotDevice
	if err := h.DB.Omit("SecretHash").Where("plant_id IN ?", sc.PlantIDs).Order("plant_id, iot_code").Find(&rows).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备台账读取失败")
		return
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"iotCode", "name", "productKey", "plantId", "targetType", "targetId", "lng", "lat", "battery"})
	for _, d := range rows {
		fields := []string{d.IotCode, d.Name, d.ProductKey, strconv.FormatUint(uint64(d.PlantID), 10), d.TargetType, strconv.FormatUint(uint64(d.TargetID), 10), strconv.FormatFloat(d.Lng, 'f', -1, 64), strconv.FormatFloat(d.Lat, 'f', -1, 64), strconv.FormatBool(d.Battery)}
		for _, i := range []int{0, 1, 2, 4} {
			fields[i] = t29i6CSVCell(fields[i])
		}
		_ = w.Write(fields)
	}
	w.Flush()
	if w.Error() != nil {
		resp.Fail(c, http.StatusInternalServerError, "生成设备台账失败")
		return
	}
	if c.Query("format") == "json" {
		resp.OK(c, gin.H{"csv": buf.String()})
		return
	}
	c.Header("Content-Disposition", "attachment; filename=iot-devices.csv")
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func t29i6CSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "@") {
		return "'" + value
	}
	return value
}

func (h *H) t29i6DeviceImport(c *gin.Context) {
	sc, ok := t29i6DeviceScope(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	r := csv.NewReader(c.Request.Body)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "CSV 文件为空或无法读取")
		return
	}
	want := []string{"iotCode", "name", "productKey", "plantId", "targetType", "targetId", "lng", "lat", "battery"}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	if len(header) != len(want) || strings.Join(header, ",") != strings.Join(want, ",") {
		resp.Fail(c, http.StatusBadRequest, "CSV 表头必须为 iotCode,name,productKey,plantId,targetType,targetId,lng,lat,battery")
		return
	}
	inputs := make([]t29i6DeviceInput, 0)
	seen := map[string]bool{}
	for line := 2; ; line++ {
		fields, readErr := r.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil || len(fields) != len(want) {
			resp.Fail(c, http.StatusBadRequest, "CSV 第 "+strconv.Itoa(line)+" 行格式错误")
			return
		}
		plantID, e1 := strconv.ParseUint(strings.TrimSpace(fields[3]), 10, 32)
		targetID, e2 := strconv.ParseUint(strings.TrimSpace(fields[5]), 10, 32)
		lng, e3 := strconv.ParseFloat(strings.TrimSpace(fields[6]), 64)
		lat, e4 := strconv.ParseFloat(strings.TrimSpace(fields[7]), 64)
		battery, e5 := strconv.ParseBool(strings.TrimSpace(fields[8]))
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil {
			resp.Fail(c, http.StatusBadRequest, "CSV 第 "+strconv.Itoa(line)+" 行包含无效数值")
			return
		}
		in := t29i6DeviceInput{IotCode: fields[0], Name: fields[1], ProductKey: fields[2], PlantID: uint(plantID), TargetType: fields[4], TargetID: uint(targetID), Lng: lng, Lat: lat, Battery: battery}
		if msg := h.t29i6DeviceValidate(sc, &in, false); msg != "" {
			resp.Fail(c, http.StatusBadRequest, "CSV 第 "+strconv.Itoa(line)+" 行："+msg)
			return
		}
		if seen[in.IotCode] {
			resp.Fail(c, http.StatusBadRequest, "CSV 中存在重复设备码："+in.IotCode)
			return
		}
		seen[in.IotCode] = true
		inputs = append(inputs, in)
		if len(inputs) > 1000 {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "单次最多导入 1000 台设备")
			return
		}
	}
	if len(inputs) == 0 {
		resp.Fail(c, http.StatusBadRequest, "CSV 没有设备记录")
		return
	}
	if len(inputs) > 1000 {
		resp.Fail(c, http.StatusRequestEntityTooLarge, "单次最多导入 1000 台设备")
		return
	}
	var existing int64
	codes := make([]string, 0, len(inputs))
	for _, in := range inputs {
		codes = append(codes, in.IotCode)
	}
	if err := h.DB.Model(&IotDevice{}).Where("iot_code IN ?", codes).Count(&existing).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查设备码失败")
		return
	}
	if existing > 0 {
		resp.Fail(c, http.StatusConflict, "部分设备码已存在，未导入任何记录")
		return
	}
	credentials := make([]gin.H, 0, len(inputs))
	stagedKeys := make([]*t29i3StagedKey, 0, len(inputs))
	defer func() {
		for _, sk := range stagedKeys {
			sk.Rollback()
		}
	}()
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		for _, in := range inputs {
			secret, err := t29i6NewSecret()
			if err != nil {
				return err
			}
			staged, secretHash, err := t29i6StageSecret(in.IotCode, secret)
			if err != nil {
				return err
			}
			stagedKeys = append(stagedKeys, staged)
			dev := IotDevice{IotCode: in.IotCode, Name: in.Name, ProductKey: in.ProductKey, PlantID: in.PlantID, TargetType: in.TargetType, TargetID: in.TargetID, Lng: in.Lng, Lat: in.Lat, Battery: in.Battery, SecretHash: secretHash}
			if err := tx.Create(&dev).Error; err != nil {
				return err
			}
			credentials = append(credentials, gin.H{"iotCode": in.IotCode, "secret": secret})
		}
		for _, sk := range stagedKeys {
			if err := sk.Commit(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "设备批量导入失败，未写入部分数据")
		return
	}
	for _, sk := range stagedKeys {
		sk.Finalize()
	}
	resp.OK(c, gin.H{"imported": len(inputs), "credentials": credentials, "credentialNote": "设备密钥仅本次返回；导出文件不包含密钥，请先保存密钥清单并安全交付设备。"})
}
