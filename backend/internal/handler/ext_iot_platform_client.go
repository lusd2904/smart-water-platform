package handler

// ext_iot_platform_client.go 对接独立 Rust 物联网平台（/internal/v1/*）的轻量 HTTP 客户端与状态探针。
// 未配置 SW_IOT_PLATFORM_URL 或平台不可达时，平滑降级至内置 Go 物联网模式。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

var iotPlatformHTTPClient = &http.Client{Timeout: 2 * time.Second}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if h != nil {
			iotSetNonceStore(h.Cache)
		}
		a.GET("/iot/platform/status", h.iotPlatformStatus)
	})
}

func iotPlatformBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("SW_IOT_PLATFORM_URL")), "/")
}

func iotPlatformInternalToken() string {
	return strings.TrimSpace(os.Getenv("SW_IOT_INTERNAL_TOKEN"))
}

func iotPlatformNewRequest(ctx context.Context, method, path string, payload any) (*http.Request, error) {
	base := iotPlatformBaseURL()
	if base == "" {
		return nil, errors.New("未配置 SW_IOT_PLATFORM_URL")
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("序列化平台请求失败: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, fmt.Errorf("构造平台请求失败: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token := iotPlatformInternalToken(); token != "" {
		req.Header.Set("X-Internal-Token", token)
	}
	return req, nil
}

func (h *H) iotPlatformStatus(c *gin.Context) {
	base := iotPlatformBaseURL()
	if base == "" {
		resp.OK(c, gin.H{
			"mode":      "embedded-go",
			"connected": false,
			"note":      "未配置独立 Rust 物联网平台（SW_IOT_PLATFORM_URL），当前运行内置 Go 物联网模式",
		})
		return
	}
	req, err := iotPlatformNewRequest(c.Request.Context(), http.MethodGet, "/internal/v1/status", nil)
	if err != nil {
		resp.OK(c, gin.H{
			"mode":      "embedded-go",
			"connected": false,
			"error":     "Rust 物联网平台暂不可达",
			"note":      "已平滑降级至内置 Go 物联网模式",
		})
		return
	}
	r, err := iotPlatformHTTPClient.Do(req)
	if err != nil {
		resp.OK(c, gin.H{
			"mode":      "embedded-go",
			"connected": false,
			"error":     "Rust 物联网平台暂不可达",
			"note":      "已平滑降级至内置 Go 物联网模式",
		})
		return
	}
	defer r.Body.Close()
	if r.StatusCode < http.StatusOK || r.StatusCode >= http.StatusMultipleChoices {
		resp.OK(c, gin.H{
			"mode":      "embedded-go",
			"connected": false,
			"error":     "Rust 物联网平台暂不可达",
			"note":      "已平滑降级至内置 Go 物联网模式",
		})
		return
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&out); err != nil || out == nil {
		resp.OK(c, gin.H{
			"mode":      "embedded-go",
			"connected": false,
			"error":     "Rust 物联网平台暂不可达",
			"note":      "已平滑降级至内置 Go 物联网模式",
		})
		return
	}
	out["connected"] = true
	resp.OK(c, out)
}

func iotPlatformGetShadow(code string) (map[string]any, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("设备编码不能为空")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := iotPlatformNewRequest(ctx, http.MethodGet, "/internal/v1/devices/"+url.PathEscape(code)+"/shadow", nil)
	if err != nil {
		return nil, err
	}
	r, err := iotPlatformHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询 Rust 平台设备影子失败: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode < http.StatusOK || r.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("查询 Rust 平台设备影子返回异常状态码: %d", r.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("解析 Rust 平台设备影子失败: %w", err)
	}
	return out, nil
}

func iotPlatformPutDesired(code string, desired map[string]any) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return errors.New("设备编码不能为空")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := iotPlatformNewRequest(ctx, http.MethodPut, "/internal/v1/devices/"+url.PathEscape(code)+"/desired", desired)
	if err != nil {
		return err
	}
	r, err := iotPlatformHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("下发设备期望值至 Rust 平台失败: %w", err)
	}
	defer r.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	if r.StatusCode < http.StatusOK || r.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("下发设备期望值至 Rust 平台返回异常状态码: %d", r.StatusCode)
	}
	return nil
}

func iotPlatformPublishCommand(cmd dispatchCommand) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	payload := map[string]any{
		"command_id":      cmd.CommandID,
		"order_id":        cmd.OrderID,
		"source":          cmd.Source,
		"plant_id":        cmd.PlantID,
		"plant_code":      iotPlantCode(cmd.PlantID),
		"target_type":     cmd.TargetType,
		"target_id":       cmd.TargetID,
		"target_name":     cmd.TargetName,
		"product_key":     cmd.ProductKey,
		"device_code":     cmd.DeviceCode,
		"point_code":      cmd.PointCode,
		"action":          cmd.Action,
		"parameters":      cmd.Parameters,
		"issued_by":       cmd.IssuedBy,
		"issued_at":       cmd.IssuedAt,
		"timeout_seconds": cmd.TimeoutSeconds,
	}
	req, err := iotPlatformNewRequest(ctx, http.MethodPost, "/internal/v1/commands", payload)
	if err != nil {
		return err
	}
	r, err := iotPlatformHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("发布调度命令至 Rust 平台失败: %w", err)
	}
	defer r.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	if r.StatusCode < http.StatusOK || r.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("发布调度命令至 Rust 平台返回异常状态码: %d", r.StatusCode)
	}
	return nil
}
