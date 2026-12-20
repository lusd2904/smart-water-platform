package handler

// ============================================================================
// T51-02：统一附件与影像留证基础设施
//
// 架构约束：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/files/*；
//   - 挂载 t51AttAudit()（封装 h.bizAudit() 并避免 multipart 超过 1MB 被截断）与 h.bizLoad()，
//     全部接口位于鉴权路由组内，严禁放开无认证路径；
//   - 全部非导出符号均以 t51Att 为前缀，显式列名避开 MySQL 8.0 保留字，兼容 MySQL 8.0 & SQLite；
//   - 导出 PolishT51AttachmentDemoData(db *gorm.DB) error（严格空库守卫与幂等初始化）。
// ============================================================================

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t51AttMaxBytes int64 = 10 << 20 // 10 MB
	t51AttMaxForm  int64 = 12 << 20 // 允许 multipart 头部开销
)

var t51AttAllowedExts = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".svg":  "image/svg+xml; charset=utf-8",
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".csv":  "text/csv; charset=utf-8",
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT51Attachments(a) })
}

// ---------------------------------------------------------------- 数据模型

// T51BizAttachment 统一业务佐证附件与影像留证元数据表
type T51BizAttachment struct {
	model.Base
	FileCode     string `gorm:"column:file_code;size:64;uniqueIndex" json:"fileCode"`
	BizType      string `gorm:"column:biz_type;size:48;index" json:"bizType"`
	BizID        uint   `gorm:"column:biz_id;index" json:"bizId"`
	PlantID      uint   `gorm:"column:plant_id;index" json:"plantId"`
	OrigName     string `gorm:"column:orig_name;size:255" json:"origName"`
	StoredName   string `gorm:"column:stored_name;size:255" json:"storedName"`
	MimeType     string `gorm:"column:mime_type;size:128" json:"mimeType"`
	SizeBytes    int64  `gorm:"column:size_bytes" json:"sizeBytes"`
	Sha256Hex    string `gorm:"column:sha256_hex;size:64" json:"sha256Hex"`
	Category     string `gorm:"column:category;size:32" json:"category"`
	UploaderID   uint   `gorm:"column:uploader_id" json:"uploaderId"`
	UploaderName string `gorm:"column:uploader_name;size:64" json:"uploaderName"`
	Note         string `gorm:"column:note;size:512" json:"note"`
}

func (T51BizAttachment) TableName() string { return "t51_biz_attachments" }

// ---------------------------------------------------------------- 存储与安全工具

func t51AttUploadDir() string {
	if d := strings.TrimSpace(os.Getenv("SW_UPLOAD_DIR")); d != "" {
		return d
	}
	return "./uploads"
}

func t51AttEnsureDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return "", err
	}
	return abs, nil
}

// t51AttSafeBaseName 清除路径分隔符、空字符与控制字符，仅保留安全的基础文件名。
func t51AttSafeBaseName(raw string) string {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = strings.ReplaceAll(s, "\x00", "")
	s = filepath.Base(strings.TrimSpace(s))
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." {
		return "attachment"
	}
	runes := []rune(s)
	if len(runes) > 180 {
		ext := filepath.Ext(s)
		extRunes := []rune(ext)
		keep := 180 - len(extRunes)
		if keep < 1 {
			s = string(runes[:180])
		} else {
			s = string(runes[:keep]) + ext
		}
	}
	return s
}

func t51AttResolvePath(baseDir, storedName string) (string, error) {
	cleaned := filepath.ToSlash(strings.TrimSpace(storedName))
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "\x00") {
		return "", errors.New("非法文件路径")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	target := filepath.Clean(filepath.Join(absBase, filepath.FromSlash(cleaned)))
	rel, err := filepath.Rel(absBase, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return "", errors.New("文件路径越界")
	}
	return target, nil
}

func t51AttGenCode() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("ATT-%s-%s", bizNow().Format("20060102"), strings.ToUpper(hex.EncodeToString(buf))), nil
}

func t51AttMimeFor(ext string) string {
	if m, ok := t51AttAllowedExts[strings.ToLower(ext)]; ok {
		return m
	}
	return "application/octet-stream"
}

func t51AttTruncate(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > maxRunes {
		return string(r[:maxRunes])
	}
	return string(r)
}

func t51AttParseUintField(raw string) (uint, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return uint(v), true
}

func t51AttCanDelete(b *bizCtx, rec *T51BizAttachment) bool {
	if b == nil || b.sc == nil || rec == nil {
		return false
	}
	if b.admin() {
		return true
	}
	if b.sc.UserID > 0 && rec.UploaderID == b.sc.UserID {
		return true
	}
	return b.can("report.daily.approve") || b.can("finance.approve") || b.can("safety.hazard.accept")
}

// t51AttAudit 复用 h.bizAudit()，但对 multipart/form-data 上传跳过 1MB body 预读截断，
// 改在响应结束后写入精简元数据审计日志，确保 10MB 以内文件完整落盘且超限可准确返回 400。
func (h *H) t51AttAudit() gin.HandlerFunc {
	base := h.bizAudit()
	return func(c *gin.Context) {
		ct := strings.ToLower(c.GetHeader("Content-Type"))
		if c.Request.Method != http.MethodPost || !strings.HasPrefix(ct, "multipart/form-data") {
			base(c)
			return
		}
		t0 := time.Now()
		c.Next()
		sc := mw.Get(c)
		if sc == nil {
			return
		}
		var u model.User
		h.DB.Limit(1).Find(&u, sc.UserID)
		action := bizRouteNames[c.Request.Method+" "+c.FullPath()]
		if action == "" {
			action = "上传佐证附件"
		}
		body := c.GetString("t51_att_audit_meta")
		if body == "" {
			body = fmt.Sprintf("(multipart/form-data，%d 字节)", c.Request.ContentLength)
		}
		h.DB.Create(&BizAuditLog{
			TS: time.Now(), UserID: sc.UserID, Username: u.Username, Name: u.Name,
			Role: sc.Role, OrgPath: sc.Org.Path, OrgName: sc.Org.Name,
			Method: c.Request.Method, Path: c.Request.URL.Path, Action: action,
			Status: c.Writer.Status(), IP: c.ClientIP(), Body: body,
			Ms: time.Since(t0).Milliseconds(),
		})
	}
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT51Attachments(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&T51BizAttachment{}); err != nil {
			fmt.Println("t51att automigrate:", err)
		}
		if _, err := t51AttEnsureDir(t51AttUploadDir()); err != nil {
			fmt.Println("t51att mkdir:", err)
		}
		if h.DemoSeedEnabled() {
			_ = PolishT51AttachmentDemoData(h.DB)
		}
	}

	g := a.Group("/biz/files", h.t51AttAudit(), h.bizLoad())
	bizR(g, http.MethodGet, "", "查询佐证附件列表", h.t51AttList)
	bizR(g, http.MethodGet, "/", "查询佐证附件列表", h.t51AttList)
	bizR(g, http.MethodPost, "/upload", "上传佐证附件", h.t51AttUpload)
	bizR(g, http.MethodGet, "/:id/preview", "在线预览佐证附件", h.t51AttPreview)
	bizR(g, http.MethodGet, "/:id/download", "下载佐证附件", h.t51AttDownload)
	bizR(g, http.MethodPost, "/:id/delete", "删除佐证附件", h.t51AttDelete)
}

// ---------------------------------------------------------------- 接口实现

func (h *H) t51AttList(c *gin.Context) {
	sc := mw.Get(c)
	if sc == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}
	q := h.DB.Model(&T51BizAttachment{})

	if len(sc.PlantIDs) > 0 {
		q = q.Where("plant_id = 0 OR plant_id IN ?", sc.PlantIDs)
	} else {
		q = q.Where("plant_id = 0")
	}

	if bizType := strings.TrimSpace(c.Query("bizType")); bizType != "" {
		q = q.Where("biz_type = ?", bizType)
	}
	if rawID := strings.TrimSpace(c.Query("bizId")); rawID != "" {
		bizID, ok := t51AttParseUintField(rawID)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "bizId 参数非法")
			return
		}
		if bizID > 0 {
			q = q.Where("biz_id = ?", bizID)
		}
	}
	if rawPID := strings.TrimSpace(c.Query("plantId")); rawPID != "" {
		pid, ok := t51AttParseUintField(rawPID)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "plantId 参数非法")
			return
		}
		if pid > 0 {
			if !bizHasPlant(sc, pid) {
				resp.Fail(c, http.StatusForbidden, "无权访问该厂站附件")
				return
			}
			q = q.Where("plant_id = ?", pid)
		}
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}

	var list []T51BizAttachment
	if err := q.Order("id desc").Limit(500).Find(&list).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询附件失败："+err.Error())
		return
	}
	resp.OK(c, gin.H{
		"list":  list,
		"items": list,
		"total": len(list),
	})
}

func (h *H) t51AttUpload(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	if sc == nil || b == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, t51AttMaxForm)
	if err := c.Request.ParseMultipartForm(4 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			resp.Fail(c, http.StatusBadRequest, "文件超过单文件 10MB 限制")
			return
		}
		resp.Fail(c, http.StatusBadRequest, "解析上传表单失败："+err.Error())
		return
	}
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()

	bizType := t51AttTruncate(c.PostForm("bizType"), 48)
	if bizType == "" {
		resp.Fail(c, http.StatusBadRequest, "bizType 不能为空")
		return
	}
	bizID, ok := t51AttParseUintField(c.PostForm("bizId"))
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "bizId 参数非法")
		return
	}
	plantID, ok := t51AttParseUintField(c.PostForm("plantId"))
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "plantId 参数非法")
		return
	}
	if plantID > 0 && !bizHasPlant(sc, plantID) {
		resp.Fail(c, http.StatusForbidden, "无权向该厂站上传附件")
		return
	}

	category := t51AttTruncate(c.PostForm("category"), 32)
	if category == "" {
		category = "evidence"
	}
	note := t51AttTruncate(c.PostForm("note"), 512)

	fh, err := c.FormFile("file")
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "请选择待上传文件")
		return
	}
	if fh.Size > t51AttMaxBytes {
		resp.Fail(c, http.StatusBadRequest, "文件超过单文件 10MB 限制")
		return
	}

	origName := t51AttSafeBaseName(fh.Filename)
	ext := strings.ToLower(filepath.Ext(origName))
	mimeType, allowed := t51AttAllowedExts[ext]
	if !allowed {
		resp.Fail(c, http.StatusBadRequest, "不支持的文件格式，仅允许图片/SVG/PDF/Office/CSV")
		return
	}

	src, err := fh.Open()
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "无法读取上传文件")
		return
	}
	defer src.Close()

	baseDir, err := t51AttEnsureDir(t51AttUploadDir())
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建存储目录失败："+err.Error())
		return
	}

	fileCode, err := t51AttGenCode()
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生成文件编码失败")
		return
	}
	storedName := bizNow().Format("200601") + "/" + fileCode + ext
	targetPath, err := t51AttResolvePath(baseDir, storedName)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "非法存储路径")
		return
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建附件子目录失败")
		return
	}

	dst, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存附件文件失败")
		return
	}

	hasher := sha256.New()
	limited := io.LimitReader(src, t51AttMaxBytes+1)
	written, copyErr := io.Copy(io.MultiWriter(dst, hasher), limited)
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(targetPath)
		resp.Fail(c, http.StatusInternalServerError, "写入附件文件失败")
		return
	}
	if written == 0 {
		_ = os.Remove(targetPath)
		resp.Fail(c, http.StatusBadRequest, "不能上传空文件")
		return
	}
	if written > t51AttMaxBytes {
		_ = os.Remove(targetPath)
		resp.Fail(c, http.StatusBadRequest, "文件超过单文件 10MB 限制")
		return
	}

	shaHex := hex.EncodeToString(hasher.Sum(nil))
	uploaderName := strings.TrimSpace(b.User.Name)
	if uploaderName == "" {
		uploaderName = strings.TrimSpace(b.User.Username)
	}
	if uploaderName == "" {
		uploaderName = fmt.Sprintf("用户#%d", sc.UserID)
	}

	rec := T51BizAttachment{
		FileCode:     fileCode,
		BizType:      bizType,
		BizID:        bizID,
		PlantID:      plantID,
		OrigName:     origName,
		StoredName:   storedName,
		MimeType:     mimeType,
		SizeBytes:    written,
		Sha256Hex:    shaHex,
		Category:     category,
		UploaderID:   sc.UserID,
		UploaderName: t51AttTruncate(uploaderName, 64),
		Note:         note,
	}
	if err := h.DB.Create(&rec).Error; err != nil {
		_ = os.Remove(targetPath)
		resp.Fail(c, http.StatusInternalServerError, "写入附件记录失败："+err.Error())
		return
	}

	metaBytes, _ := json.Marshal(gin.H{
		"fileCode":  rec.FileCode,
		"bizType":   rec.BizType,
		"bizId":     rec.BizID,
		"plantId":   rec.PlantID,
		"origName":  rec.OrigName,
		"sizeBytes": rec.SizeBytes,
		"sha256Hex": rec.Sha256Hex,
	})
	c.Set("t51_att_audit_meta", string(metaBytes))
	resp.OK(c, rec)
}

func (h *H) t51AttServe(c *gin.Context, download bool) {
	sc := mw.Get(c)
	if sc == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}
	id, ok := t51AttParseUintField(c.Param("id"))
	if !ok || id == 0 {
		resp.Fail(c, http.StatusBadRequest, "附件ID非法")
		return
	}
	var rec T51BizAttachment
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "附件不存在")
		return
	}
	if rec.PlantID > 0 && !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站附件")
		return
	}

	targetPath, err := t51AttResolvePath(t51AttUploadDir(), rec.StoredName)
	if err != nil {
		resp.Fail(c, http.StatusForbidden, "非法文件路径")
		return
	}
	f, err := os.Open(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			resp.Fail(c, http.StatusNotFound, "附件文件不存在")
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "读取附件失败")
		return
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(rec.OrigName))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(rec.StoredName))
	}
	mime := rec.MimeType
	if mime == "" {
		mime = t51AttMimeFor(ext)
	}
	safeName := t51AttSafeBaseName(rec.OrigName)
	disp := "inline"
	if download {
		disp = "attachment"
	}
	c.Header("Content-Type", mime)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disp, url.PathEscape(safeName)))
	if ext == ".svg" || strings.Contains(strings.ToLower(mime), "svg") {
		c.Header("Content-Security-Policy", "sandbox")
	}
	if stat, err := f.Stat(); err == nil {
		c.Header("Content-Length", strconv.FormatInt(stat.Size(), 10))
	}
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, f)
}

func (h *H) t51AttPreview(c *gin.Context)  { h.t51AttServe(c, false) }
func (h *H) t51AttDownload(c *gin.Context) { h.t51AttServe(c, true) }

func (h *H) t51AttDelete(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	if sc == nil || b == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}
	id, ok := t51AttParseUintField(c.Param("id"))
	if !ok || id == 0 {
		resp.Fail(c, http.StatusBadRequest, "附件ID非法")
		return
	}
	var rec T51BizAttachment
	if err := h.DB.First(&rec, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "附件不存在")
		return
	}
	if rec.PlantID > 0 && !bizHasPlant(sc, rec.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权删除该厂站附件")
		return
	}
	if !t51AttCanDelete(b, &rec) {
		resp.Fail(c, http.StatusForbidden, "仅管理员、上传人本人或审批负责人可删除附件")
		return
	}

	if err := h.DB.Delete(&rec).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "删除附件记录失败："+err.Error())
		return
	}
	if targetPath, err := t51AttResolvePath(t51AttUploadDir(), rec.StoredName); err == nil {
		if rmErr := os.Remove(targetPath); rmErr != nil && !os.IsNotExist(rmErr) {
			fmt.Println("t51att remove file:", rmErr)
		}
	}
	resp.OK(c, gin.H{"deleted": true, "id": rec.ID})
}

// ---------------------------------------------------------------- 幂等电子佐证图初始化

type t51AttDemoSpec struct {
	fileCode    string
	bizType     string
	tableName   string
	altTable    string
	category    string
	origName    string
	title       string
	subtitle    string
	badge       string
	accentColor string
	rows        [][2]string
	stampText   string
	note        string
}

func t51AttEscXML(s string) string {
	var buf strings.Builder
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func t51AttBuildSVG(spec t51AttDemoSpec, plantName string, bizID uint, dateStr string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="840" height="520" viewBox="0 0 840 520">` + "\n")
	b.WriteString(`<rect width="840" height="520" fill="#f8fafc"/>` + "\n")
	b.WriteString(`<rect x="24" y="24" width="792" height="472" rx="12" fill="#ffffff" stroke="#cbd5e1" stroke-width="1.5"/>` + "\n")
	b.WriteString(fmt.Sprintf(`<rect x="24" y="24" width="792" height="84" rx="12" fill="%s"/>`, spec.accentColor) + "\n")
	b.WriteString(fmt.Sprintf(`<rect x="24" y="84" width="792" height="24" fill="%s"/>`, spec.accentColor) + "\n")
	b.WriteString(`<text x="52" y="64" fill="#ffffff" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="22" font-weight="700">` + t51AttEscXML(spec.title) + `</text>` + "\n")
	b.WriteString(`<text x="52" y="90" fill="#e2e8f0" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13">` + t51AttEscXML(spec.subtitle) + `</text>` + "\n")
	b.WriteString(`<rect x="650" y="48" width="136" height="32" rx="16" fill="#ffffff" fill-opacity="0.22"/>` + "\n")
	b.WriteString(`<text x="718" y="69" text-anchor="middle" fill="#ffffff" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13" font-weight="600">` + t51AttEscXML(spec.badge) + `</text>` + "\n")

	// 元信息栏
	b.WriteString(`<rect x="52" y="130" width="736" height="44" rx="6" fill="#f1f5f9"/>` + "\n")
	b.WriteString(fmt.Sprintf(`<text x="70" y="157" fill="#334155" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13">归属厂站：<tspan font-weight="600" fill="#0f172a">%s</tspan></text>`, t51AttEscXML(plantName)) + "\n")
	b.WriteString(fmt.Sprintf(`<text x="360" y="157" fill="#334155" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13">关联单据：<tspan font-weight="600" fill="#0f172a">%s #%d</tspan></text>`, t51AttEscXML(spec.bizType), bizID) + "\n")
	b.WriteString(fmt.Sprintf(`<text x="615" y="157" fill="#334155" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13">归档日期：<tspan font-weight="600" fill="#0f172a">%s</tspan></text>`, t51AttEscXML(dateStr)) + "\n")

	// 核验明细表
	b.WriteString(`<rect x="52" y="196" width="736" height="218" rx="8" fill="#ffffff" stroke="#e2e8f0" stroke-width="1"/>` + "\n")
	y := 200
	for i, row := range spec.rows {
		rowY := y + i*43
		if i%2 == 1 {
			b.WriteString(fmt.Sprintf(`<rect x="53" y="%d" width="734" height="43" fill="#f8fafc"/>`, rowY) + "\n")
		}
		if i > 0 {
			b.WriteString(fmt.Sprintf(`<line x1="52" y1="%d" x2="788" y2="%d" stroke="#e2e8f0" stroke-width="1"/>`, rowY, rowY) + "\n")
		}
		b.WriteString(fmt.Sprintf(`<line x1="260" y1="%d" x2="260" y2="%d" stroke="#e2e8f0" stroke-width="1"/>`, rowY, rowY+43) + "\n")
		b.WriteString(fmt.Sprintf(`<text x="72" y="%d" fill="#475569" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13" font-weight="600">%s</text>`, rowY+27, t51AttEscXML(row[0])) + "\n")
		b.WriteString(fmt.Sprintf(`<text x="282" y="%d" fill="#0f172a" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="13">%s</text>`, rowY+27, t51AttEscXML(row[1])) + "\n")
	}

	// 电子核验印章
	b.WriteString(`<g transform="translate(690,398) rotate(-14)">` + "\n")
	b.WriteString(`<circle cx="0" cy="0" r="46" fill="none" stroke="#dc2626" stroke-width="2.5" stroke-opacity="0.72"/>` + "\n")
	b.WriteString(`<circle cx="0" cy="0" r="39" fill="none" stroke="#dc2626" stroke-width="1" stroke-opacity="0.55"/>` + "\n")
	b.WriteString(`<text x="0" y="-4" text-anchor="middle" fill="#dc2626" fill-opacity="0.82" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="12" font-weight="700">电子留证专用章</text>` + "\n")
	b.WriteString(`<text x="0" y="16" text-anchor="middle" fill="#dc2626" fill-opacity="0.82" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="11" font-weight="600">` + t51AttEscXML(spec.stampText) + `</text>` + "\n")
	b.WriteString(`</g>` + "\n")

	// 页脚
	b.WriteString(`<line x1="52" y1="438" x2="788" y2="438" stroke="#cbd5e1" stroke-width="1" stroke-dasharray="4 4"/>` + "\n")
	b.WriteString(fmt.Sprintf(`<text x="52" y="466" fill="#64748b" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="12">文件编码：%s  |  分类：%s  |  智慧水务平台统一电子影像留档</text>`, t51AttEscXML(spec.fileCode), t51AttEscXML(spec.category)) + "\n")
	b.WriteString(`<text x="788" y="466" text-anchor="end" fill="#64748b" font-family="PingFang SC, Microsoft YaHei, sans-serif" font-size="12">SHA-256 防篡改校验</text>` + "\n")
	b.WriteString(`</svg>` + "\n")
	return []byte(b.String())
}

func t51AttFirstRef(db *gorm.DB, tableName, altTable string, fallbackPlantID uint) (uint, uint) {
	type refRow struct {
		ID      uint `gorm:"column:id"`
		PlantID uint `gorm:"column:plant_id"`
	}
	for _, tbl := range []string{tableName, altTable} {
		if tbl == "" || !db.Migrator().HasTable(tbl) {
			continue
		}
		var row refRow
		if err := db.Table(tbl).Select("id, plant_id").Order("id asc").Limit(1).Find(&row).Error; err == nil && row.ID > 0 {
			pid := row.PlantID
			if pid == 0 {
				pid = fallbackPlantID
			}
			return row.ID, pid
		}
	}
	return 1, fallbackPlantID
}

// PolishT51AttachmentDemoData 按 file_code 幂等生成 6 份电子佐证 SVG 影像与元数据记录。
// 严格空库守卫：db == nil 或无 plants 表或 plants 为空时直接返回 nil，不建表不写数。
func PolishT51AttachmentDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil || len(plants) == 0 {
		return nil
	}
	if err := db.AutoMigrate(&T51BizAttachment{}); err != nil {
		return err
	}
	baseDir, err := t51AttEnsureDir(t51AttUploadDir())
	if err != nil {
		return err
	}

	plantNames := make(map[uint]string, len(plants))
	for _, p := range plants {
		name := strings.TrimSpace(p.ShortName)
		if name == "" {
			name = strings.TrimSpace(p.Name)
		}
		plantNames[p.ID] = name
	}

	uploaderID := uint(1)
	uploaderName := "系统归档"
	if db.Migrator().HasTable("users") {
		var u model.User
		if err := db.Order("id asc").Limit(1).Find(&u).Error; err == nil && u.ID > 0 {
			uploaderID = u.ID
			if strings.TrimSpace(u.Name) != "" {
				uploaderName = u.Name
			} else if strings.TrimSpace(u.Username) != "" {
				uploaderName = u.Username
			}
		}
	}

	dateStr := bizToday()
	ym := bizNow().Format("200601")

	specs := []t51AttDemoSpec{
		{
			fileCode: "ATT-T51-GB5749-001", bizType: "gb5749", tableName: "t48_gb5749_full_reports",
			category: "report", origName: "GB5749-2022_出厂水全项检测报告摘要.svg",
			title: "GB 5749-2022 出厂水全项检测报告摘要", subtitle: "生活饮用水卫生标准 97 项指标合规核验归档件",
			badge: "检测合格", accentColor: "#0284c7", stampText: "水质核验",
			rows: [][2]string{
				{"执行标准", "GB 5749-2022《生活饮用水卫生标准》"},
				{"检测范围", "微生物 / 毒理 / 感官性状 / 放射性（97 项全检）"},
				{"关键指标", "浊度 0.14 NTU ｜ 游离氯 0.62 mg/L ｜ 菌落总数 未检出"},
				{"综合结论", "全部检测项目符合国家饮用水卫生标准限值要求"},
				{"复核机构", "市级饮用水卫生检测中心（CMA 资质核验）"},
			},
			note: "出厂水 GB 5749-2022 全项检测报告电子摘要",
		},
		{
			fileCode: "ATT-T51-SECCLN-002", bizType: "sec_clean", tableName: "t50_sec_pump_handovers", altTable: "t50_sec_clean_records",
			category: "evidence", origName: "二次供水蓄水设施清洗消毒留证卡.svg",
			title: "二次供水蓄水设施清洗消毒留证卡", subtitle: "水箱排空刷洗、紫外消毒及余氯复测闭环凭证",
			badge: "闭环合格", accentColor: "#0891b2", stampText: "洗消确认",
			rows: [][2]string{
				{"作业类型", "半年度法定蓄水设施清洗消毒与水质复检"},
				{"消毒工艺", "高压冲洗 + 二氧化氯浸泡消毒 + 清水置换"},
				{"复测结果", "余氯 0.58 mg/L ｜ 浑浊度 0.21 NTU ｜ pH 7.36"},
				{"影像要点", "清洗前积垢排查 / 作业防护 / 完工密封铅封完好"},
				{"现场验收", "物业管理方与统管运维班组双签字确认"},
			},
			note: "二次供水清洗消毒现场核验电子留证图",
		},
		{
			fileCode: "ATT-T51-SLUDGE-003", bizType: "sludge", tableName: "t50_sludge_disposals", altTable: "t41_sludge_manifests",
			category: "manifest", origName: "污泥转移处置五联单核验回执.svg",
			title: "污泥转移处置电子联单核验回执", subtitle: "产生、运输、称重、焚烧处置全链路重量核对单",
			badge: "联单平衡", accentColor: "#059669", stampText: "环保核销",
			rows: [][2]string{
				{"处置去向", "集中干化焚烧 / 建材综合利用合规处置单位"},
				{"称重校核", "出厂净重与接收过磅差值 ≤ 1.2%，符合允许误差"},
				{"含水率", "脱水后含水率 58.4%，满足干基结算入厂标准"},
				{"运输轨迹", "密闭专用槽车 GPS 全程在线，无异常停留偏航"},
				{"归档要求", "同步关联月度干基结算与环保排污许可台账"},
			},
			note: "污泥安全转移处置电子联单摘要凭证",
		},
		{
			fileCode: "ATT-T51-CNTRCT-004", bizType: "contract", tableName: "t50_group_contracts",
			category: "contract", origName: "集团重点合同要件法务核验单.svg",
			title: "集团重点合同要件法务核验单", subtitle: "合同文本、变更签证与里程碑防超付审查档案",
			badge: "审核通过", accentColor: "#2563eb", stampText: "法务归档",
			rows: [][2]string{
				{"审查范围", "主合同条款、履约保函、质量保证金与变更上限"},
				{"风控规则", "累计付款严格绑定已验收里程碑，阻断超额支付"},
				{"变更管控", "累计设计变更率高于阈值时触发集团二次会签"},
				{"电子存证", "关联原件扫描件 SHA-256 指纹校验一致"},
				{"归档状态", "合同主档及附件已在法务电子档案室完成固化"},
			},
			note: "集团法务合同审查与要件归档摘要单",
		},
		{
			fileCode: "ATT-T51-PPPCON-005", bizType: "ppp_concession", tableName: "t50_ppp_concessions",
			category: "agreement", origName: "特许经营保底调价测算核定凭证.svg",
			title: "特许经营保底调价测算核定凭证", subtitle: "Take-or-Pay 水量结算与 CPI/电价/药价联动公式凭证",
			badge: "财务核定", accentColor: "#4f46e5", stampText: "结算备案",
			rows: [][2]string{
				{"协议模式", "BOT / TOT / PPP / ROT 特许经营协议框架"},
				{"结算机制", "保底水量按基准单价计费，超额部分执行阶梯折扣"},
				{"调价公式", "综合指数按电价 / 药价 / 人工 / CPI 权重加权计算"},
				{"移交准备", "期满移交重置准备金按年度计提进度实时跟踪"},
				{"核定状态", "测算底稿与听证批复摘要已完成内部联签留档"},
			},
			note: "特许经营保底水量结算与法定调价电子凭证",
		},
		{
			fileCode: "ATT-T51-GOVPKG-006", bizType: "gov_package", tableName: "t50_gov_report_packages",
			category: "filing", origName: "三部委监管上报勾稽核验回执.svg",
			title: "三部委监管上报勾稽核验回执", subtitle: "住建 / 生态 / 水利法定月报 12 项跨表一致性回执",
			badge: "勾稽通过", accentColor: "#0f766e", stampText: "报送留痕",
			rows: [][2]string{
				{"报送部门", "住房城乡建设 / 生态环境 / 水利监管平台"},
				{"勾稽校验", "水量、COD 削减、干泥产率、电耗及有效率 12 项核验"},
				{"阻断检查", "跨表逻辑阻断项 0 个，数据质量待核标识已清零"},
				{"签署留痕", "编制人填报、部门复核、主管领导签发链路完整"},
				{"回执状态", "电子上报压缩包与回执编号已固化留存备查"},
			},
			note: "三部委法定监管上报勾稽校验电子回执",
		},
	}

	for _, spec := range specs {
		bizID, plantID := t51AttFirstRef(db, spec.tableName, spec.altTable, plants[0].ID)
		plantName := plantNames[plantID]
		if plantName == "" {
			plantName = fmt.Sprintf("厂站#%d", plantID)
		}
		svgBytes := t51AttBuildSVG(spec, plantName, bizID, dateStr)
		sum := sha256.Sum256(svgBytes)
		shaHex := hex.EncodeToString(sum[:])

		var existing T51BizAttachment
		err := db.Where("file_code = ?", spec.fileCode).Limit(1).Find(&existing).Error
		if err != nil {
			return err
		}
		if existing.ID > 0 {
			if existing.BizID != bizID || existing.PlantID != plantID {
				targetPath, pErr := t51AttResolvePath(baseDir, existing.StoredName)
				if pErr != nil {
					return pErr
				}
				if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
					return err
				}
				if err := os.WriteFile(targetPath, svgBytes, 0o640); err != nil {
					return err
				}
				if err := db.Model(&T51BizAttachment{}).Where("id = ?", existing.ID).Updates(map[string]any{
					"biz_id":     bizID,
					"plant_id":   plantID,
					"size_bytes": int64(len(svgBytes)),
					"sha256_hex": shaHex,
				}).Error; err != nil {
					return err
				}
			} else if targetPath, pErr := t51AttResolvePath(baseDir, existing.StoredName); pErr == nil {
				if _, statErr := os.Stat(targetPath); os.IsNotExist(statErr) {
					if mkErr := os.MkdirAll(filepath.Dir(targetPath), 0o750); mkErr == nil {
						_ = os.WriteFile(targetPath, svgBytes, 0o640)
					}
				}
			}
			continue
		}

		storedName := ym + "/" + spec.fileCode + ".svg"
		targetPath, err := t51AttResolvePath(baseDir, storedName)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(targetPath, svgBytes, 0o640); err != nil {
			return err
		}

		rec := T51BizAttachment{
			FileCode:     spec.fileCode,
			BizType:      spec.bizType,
			BizID:        bizID,
			PlantID:      plantID,
			OrigName:     spec.origName,
			StoredName:   storedName,
			MimeType:     "image/svg+xml; charset=utf-8",
			SizeBytes:    int64(len(svgBytes)),
			Sha256Hex:    shaHex,
			Category:     spec.category,
			UploaderID:   uploaderID,
			UploaderName: t51AttTruncate(uploaderName, 64),
			Note:         spec.note,
		}
		if err := db.Create(&rec).Error; err != nil {
			return err
		}
	}
	return nil
}
