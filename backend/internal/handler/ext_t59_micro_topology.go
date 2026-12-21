package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"swplatform/internal/micro"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

type t59MicroServiceView struct {
	micro.ServiceSpec
	Status    string `json:"status"`
	LatencyMs *int64 `json:"latencyMs"`
	Ready     bool   `json:"ready"`
}

type t59MicroGatewayService struct {
	ID     micro.ServiceID `json:"id"`
	Health struct {
		Status    string `json:"status"`
		LatencyMs int64  `json:"latencyMs"`
		Ready     bool   `json:"ready"`
	} `json:"health"`
}

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.t59MicroRegisterTopology(a) }) }

func (h *H) t59MicroRegisterTopology(a *gin.RouterGroup) {
	g := a.Group("/biz/system/microservices", h.bizAudit(), h.bizLoad(), bizMenuGuard("system"))
	bizR(g, http.MethodGet, "", "微服务集群拓扑", h.t59MicroTopology)
	bizR(g, http.MethodGet, "/resolve", "微服务路由归属解析", h.t59MicroResolve)
}

func (h *H) t59MicroTopology(c *gin.Context) {
	services := micro.AllServices()
	views := make([]t59MicroServiceView, 0, len(services))
	for _, spec := range services {
		views = append(views, t59MicroServiceView{ServiceSpec: spec, Status: "unconfigured"})
	}
	mode, gatewayStatus := "monolith", "未配置 SW_GATEWAY_URL，当前使用单体兼容模式；未执行健康探测。"
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("SW_GATEWAY_URL")), "/")
	if baseURL != "" {
		mode = "microservices"
		endpoint, err := url.JoinPath(baseURL, "/api/gateway/services")
		if err == nil {
			client := &http.Client{Timeout: 2 * time.Second}
			req, reqErr := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, endpoint, nil)
			if reqErr == nil {
				res, doErr := client.Do(req)
				if doErr == nil {
					defer res.Body.Close()
					var payload struct {
						Services []t59MicroGatewayService `json:"services"`
					}
					if res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&payload) == nil {
						healthByID := make(map[micro.ServiceID]t59MicroGatewayService, len(payload.Services))
						for _, service := range payload.Services {
							healthByID[service.ID] = service
						}
						for i := range views {
							if service, ok := healthByID[views[i].ID]; ok {
								views[i].Status = service.Health.Status
								views[i].Ready = service.Health.Ready
								if service.Health.Status != "unconfigured" {
									latency := service.Health.LatencyMs
									views[i].LatencyMs = &latency
								}
							}
						}
						gatewayStatus = "已连接网关并读取服务健康快照。"
					} else {
						mode = "monolith"
						gatewayStatus = "网关响应异常或格式无效，当前按单体兼容模式展示；健康状态未确认。"
					}
				} else {
					mode = "monolith"
					gatewayStatus = "网关不可达，当前按单体兼容模式展示；健康状态未确认。"
				}
			} else {
				mode = "monolith"
				gatewayStatus = "网关地址无效，当前按单体兼容模式展示；健康状态未确认。"
			}
		} else {
			mode = "monolith"
			gatewayStatus = "网关地址无效，当前按单体兼容模式展示；健康状态未确认。"
		}
	}
	resp.OK(c, gin.H{"mode": mode, "gatewayStatus": gatewayStatus, "services": views})
}

func (h *H) t59MicroResolve(c *gin.Context) {
	path := strings.TrimSpace(c.Query("path"))
	if path == "" || !strings.HasPrefix(path, "/") {
		resp.Fail(c, http.StatusBadRequest, "path 必须非空且以 / 开头")
		return
	}
	spec := micro.RouteOwnership(path)
	matched := false
	for _, prefix := range spec.Prefixes {
		if path == prefix || strings.HasPrefix(path, strings.TrimRight(prefix, "/")+"/") {
			matched = true
			break
		}
	}
	resp.OK(c, gin.H{"id": spec.ID, "name": spec.Name, "defaultPort": spec.DefaultPort, "techStack": spec.TechStack, "prefixes": spec.Prefixes, "matchedPrefix": matched})
}
