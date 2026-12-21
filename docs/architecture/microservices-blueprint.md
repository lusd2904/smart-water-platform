# T59-01 微服务集群底座与统一 API 网关蓝图

本蓝图为现有 Go 单体和 Rust iot-platform 提供零侵入的双轨演进底座。backend/internal/micro 保存服务目录、最长边界前缀匹配、健康快照和通用运行器；backend/cmd/gateway 负责统一入口、代理、请求头透传、SSE 实时转发以及单服务故障隔离。

## 集群拓扑

~~~mermaid
flowchart LR
    U[Web / H5 / 第三方客户端] --> G[SW API Gateway :8080]
    G --> A[auth-work :18101]
    G --> S[supply :18102]
    G --> C[cis :18103]
    G --> W[wwtp :18104]
    G --> D[drainage :18105]
    G --> H[hydro :18106]
    G --> R[rural :18107]
    G --> E[eam-scm :18108]
    G --> HS[hse-env :18109]
    G --> F[finance-proj :18110]
    G --> DP[dataplatform :18111]
    G --> AI[ai-public :18112]
    G --> IOT[iot-platform Rust :8081]
    G -. 演进期默认目标 .-> M[现有 Go 单体 :8080]
    DP --> ODS[(ODS / DWD / DWS / ADS)]
    IOT --> TS[(时序库 / MQTT / 设备协议)]
~~~

## 服务目录

| 服务 | 端口 | 主要职责 | 路由前缀 |
| --- | ---: | --- | --- |
| auth-work | 18101 | 认证、组织权限、统一待办、消息 SSE、系统管理 | /api/auth、/api/org、/api/system、/api/work、/api/todo、/api/messages、/api/admin |
| supply | 18102 | 供水全链、二供、DMA、爆管仿真 | /api/supply、/api/water-supply、/api/dma |
| cis | 18103 | 营销营业、水价计费、大表强检、96xxx、报装 | /api/cis、/api/billing、/api/metering、/api/hotline、/api/installation |
| wwtp | 18104 | 污水工艺、镜检、膜系统、工业纳管、污泥、再生水、双碳 | /api/wwtp、/api/wastewater |
| drainage | 18105 | 排水厂站网河、混接、CCTV、许可执法、排口、防汛 | /api/drainage、/api/cctv、/api/outfalls、/api/flood |
| hydro | 18106 | 水利四预、水库、大坝、堤防、生态流量、灌区 | /api/hydro、/api/reservoir、/api/irrigation |
| rural | 18107 | 县域农村供水、农污三率考核补贴 | /api/rural、/api/county-water |
| eam-scm | 18108 | 设备资产 BOM、RCM、特检锁票、备件、招采 VMI | /api/eam、/api/scm、/api/equipment、/api/assets、/api/procurement |
| hse-env | 18109 | HSE 八大作业票、电气两票、双重预防、排污许可、移交档案、移动外勤 | /api/hse、/api/environment、/api/permits、/api/mobile、/api/safety |
| finance-proj | 18110 | 工程转固、合同法务防超付、预算、吨水成本、PPP、外委扣款 | /api/finance、/api/project、/api/budget、/api/contracts、/api/ppp |
| dataplatform | 18111 | ODS/DWD/DWS/ADS ELT、质量锁、血缘、SQL 迁移、运行态、ESG | /api/data、/api/dataplatform、/api/lineage、/api/data-quality、/api/esg |
| ai-public | 18112 | AI 问数、值班助手、RAG 审签、视觉预测、公众门户 | /api/ai、/api/open、/api/public |
| iot-platform | 8081 | Rust 物联网平台及 Go 适配层 | /internal/v1、/api/iot |

所有服务统一暴露 GET /healthz、GET /readyz 和 GET /meta。网关暴露 /healthz、/api/healthz、/api/gateway/services，后者返回服务元数据、路由前缀、目标地址与最新健康探针快照。

## 路由、透传与故障隔离

路由器对每个前缀执行精确相等或 / 边界判断，再选最长前缀，因此 /api/supply/overview 命中 supply，而 /api/supplyx/overview 回到默认服务。网关保留 Cookie、Authorization、X-Forwarded-For、X-Forwarded-Proto、X-Real-IP 和 X-Request-ID；缺少请求 ID 时生成 128 bit 随机十六进制值。路径含 /stream 或请求接受 text/event-stream 时关闭代理缓冲，保证 SSE 实时刷新。

每个下游代理拥有独立的 ErrorHandler。连接失败、超时和断连只返回结构化 503：{"code":503,"msg":"微服务暂时不可用，请稍后重试","data":{"service":"<id>"}}，不会改变其他服务的代理状态。后台按间隔访问下游 /healthz 和 /readyz，健康状态为 up、degraded、down 或 unconfigured；后续可在此快照之上接入熔断器、半开探测和限流策略。

访问日志统一复用 middleware.SanitizeQueryPath，token、password、secret、cookie、signature 等敏感查询值输出 [REDACTED]。

## 环境变量

~~~text
SW_GATEWAY_ADDR=:8080
SW_GATEWAY_DEFAULT_TARGET=http://backend:8080
SW_GATEWAY_HEALTH_INTERVAL_SECONDS=15
SW_GW_SVC_SUPPLY=http://svc-supply:18102
SW_GW_SVC_WWTP=http://svc-wwtp:18104
SW_GW_SVC_IOT_PLATFORM=http://iot-platform:8081
~~~

SW_GATEWAY_DEFAULT_TARGET 会填充全部未覆盖服务，适合平滑演进期单体兜底。独立服务变量使用 SW_GW_SVC_<UPPER_SNAKE>，例如 eam-scm 写作 SW_GW_SVC_EAM_SCM。未配置目标的服务显示为 unconfigured，网关仍可启动并提供拓扑发现端点。

## 双轨平滑演进

第一阶段保留现有 Go 单体作为默认目标，只把新服务地址逐个写入环境变量；客户端入口、Cookie、鉴权语义和旧 API 契约保持不变。第二阶段优先迁移边界清晰、读多写少的 iot-platform、dataplatform、ai-public， 再按供水、污水、排水、水利和农村域逐波迁移。每波迁移都先让独立服务通过 /healthz、/readyz 和回归流量验证，再切换对应前缀；出现异常时删除单个覆盖变量即可回退单体。

Rust iot-platform 继续独立管理协议解析、设备接入、时序存储和高并发连接，Go 侧只保留鉴权适配和 /api/iot 兼容层。数据中台负责跨域只读汇聚，业务服务通过事件或稳定 API 交互，避免共享业务表写入。

## 后续拆分波次

1. **波次 0：底座接入**。部署网关、补齐服务健康探针、建立环境变量和回滚开关。
2. **波次 1：IoT 与数据中台**。切换 /internal/v1、/api/iot、/api/data、/api/dataplatform，验证时序和数仓链路。
3. **波次 2：AI、公众与协同**。迁移 /api/ai、/api/open、认证、待办和消息 SSE，重点校验权限与流式连接。
4. **波次 3：供水、污水、排水、水利、农村**。按领域逐服务迁移，执行跨域报表、调度和防汛回归。
5. **波次 4：业财、设备、安全环保与 CIS**。迁移写入密集模块，启用独立数据库连接池、审计和限流策略。
6. **波次 5：单体收缩**。确认所有路由均有独立目标后，将默认目标改为只读兼容层，最后下线不再承载业务的单体模块。
