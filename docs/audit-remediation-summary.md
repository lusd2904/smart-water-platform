# 智慧水务平台审计整改闭环总结（26/26）

本文档汇总 T52–T56 五个整改阶段对全部 **26 项审计发现**（`H1–H5`、`M1–M10`、`L1–L11`）的闭环结果、实际落库代码路径、验证手段、演进架构图与后续工程守则。所有提交哈希、路径与指标均核对自当前仓库历史。

## 1. 整改阶段总览

| 阶段 | 核心主题 | 代表提交 |
| --- | --- | --- |
| **T52** | 生产零演示数据守卫、弱口令修复、Redis 底座、JWT 吊销与版本校验、RBAC/限流/事务与统一审计 | `91f6b49`、`346267f`、`1d35a29`、`717c88c`、`7d1f8d9` |
| **T53** | 时序 SQL 下推与窗口函数去 N+1、Redis Pub/Sub 与 SSE 跨实例广播、Nginx 安全头与请求体上限、启动快就绪与消除 `init()` 致命退出 | `9d96f2e`、`acdc8df`、`4216887`、`3ead00c`、`da2e6bd` |
| **T54** | 独立 Rust 物联网平台（四协议解析、`sw-iot-storage`、`sw-iot-server`）与 Go 侧鉴权缓存化/无锁刷盘/命令持久化 | `192bea7`、`1946dbd`、`56e6878`、`7b6c462` |
| **T55** | 数据中台真实数仓（ODS→DWD→DWS→ADS）、幂等 ELT 引擎、质量规则执行器、驾驶舱/三部委/双碳/预算切库 ADS | `04c2582`、`65b28ae`、`f115125`、`5777fee`、`0d1c9e9` |
| **T56** | M6 HttpOnly Cookie 全栈改造、版本化 SQL 迁移引擎与复合索引、`httputil`/`testutil` 共享底座与 AST 棘轮、真实 MySQL 8.0 集成测试与 CI 升级 | `a2faede`、`17dc618`、`a6702bc`、本次提交 |

## 2. 26/26 审计问题闭环对照表

### 2.1 高危问题（H1–H5）

| 编号 | 级别 | 原审计问题摘要 | 闭环阶段 | 关键改动与核心代码路径 | 验证手段与结果 |
| --- | --- | --- | --- | --- | --- |
| **H1** | 高危 | 生产环境关闭演示模式后仍向业务表与账号表自动写入演示数据 | T52 / T56 | 统一 `H.DemoSeedEnabled()` 守卫，覆盖 21 个 T41–T51 模块及核心 `ext_data_seed.go`、`ext_ai.go`、`ext_biz.go`、`ext_demo_accounts_polish.go`、`ext_demo_operator.go`；`DemoSeed=false` 时校准接口返回 403 | `backend/internal/handler/ext_t52_seed_gate_test.go`（`TestT52FullRegisterZeroDemoSeed`）及真实 MySQL 用例 `TestMySQLZeroDemoSeedRegister` 通过 |
| **H2** | 高危 | 演示账号口令硬编码/重复覆盖风险，生产启动缺乏安全配置强校验 | T52 | `backend/internal/config/config.go` 与 `backend/cmd/server/main.go` 增加 `cfg.ValidateSecurity()`；`ext_demo_accounts_polish.go` 与 `ext_demo_operator.go` 封口口令覆盖并接入 `DemoSeedEnabled()` | `config_test.go`、`ext_demo_accounts_polish_test.go`、`ext_demo_operator_test.go` 通过 |
| **H3** | 高危 | JWT 无吊销黑名单与令牌版本号校验，退出登录或改密后旧令牌仍可用 | T52 | `backend/internal/auth/auth.go` 签发随机 `jti` 与 `TokenVersion`；`backend/internal/model/model.go` 增加 `User.TokenVersion`；`backend/internal/middleware/middleware.go` 接入 `auth:revoked:*` 黑名单与用户快照校验；`handler.go` 实现登出吊销并联动前端登出 | `auth_test.go`、`middleware_test.go`、`ext_t52_security_test.go` 与 `TestMySQLCookieAuthRevokeAndMaxBody` 通过 |
| **H4** | 高危 | 登录接口缺乏防爆破与限流，AI/驾驶舱等关键接口存在越权或无权限守卫风险 | T52 | `handler.go` 登录增加 IP/账号双维度失败计数与锁定；`aiRateLimit()` 增加分钟/小时限流；`ext_ai.go`、`ext_biz.go`、`handler.go` 补齐 RBAC 与写事务及统一审计 `recordAudit` | `ext_t52_security_test.go`、`ai_test.go` 通过 |
| **H5** | 高危 | 跨域总览等接口伪造请求上下文，且缺乏严格的组织/厂站 fail-closed 过滤 | T53 / T56 | `backend/internal/handler/ext_crossdomain.go` 重构去除伪造上下文；`backend/internal/httputil/scope.go` 提供 `ApplyPlantScope`/`ApplyOrgPrefix`（空范围或非法列名强制 `1 = 0`） | `ext_crossdomain_test.go`、`httputil_test.go` 通过 |

### 2.2 中危问题（M1–M10）

| 编号 | 级别 | 原审计问题摘要 | 闭环阶段 | 关键改动与核心代码路径 | 验证手段与结果 |
| --- | --- | --- | --- | --- | --- |
| **M1** | 中危 | 缺乏统一缓存底座，认证、范围与热点指标每次直连数据库 | T52 / T53 | 新增 `backend/internal/cache/cache.go`（Redis 7 优先、内存兜底、窗口计数、`SetNX`、前缀删除与 Pub/Sub）；`middleware.go` 缓存用户/范围/角色；`handler.go` 缓存 `dash:group:*`、`meta:metric_defs`；`ext_cockpit_t25.go` 缓存 `ckValidRates`（30s） | `cache_test.go`、`middleware_test.go`、`ext_t53_cache_sse_test.go`、`TestCkValidRatesCache` 通过 |
| **M2** | 中危 | 时序聚合在 Go 内存计算且 `Latest` 存在 N+1 查询，批量序列查询缺失 | T53 / T56 | `backend/internal/ts/ts.go` 将 `Execute` 下推为 SQL 聚合（MySQL 使用 `DATE_FORMAT`），`Latest` 改为 `ROW_NUMBER() OVER (PARTITION BY code ORDER BY ts DESC, id DESC)` 窗口函数，新增 `SeriesMulti` 单 SQL 批查 | `ts_test.go` 及真实 MySQL 用例 `TestMySQLTimeSeriesSQLPushdownAndLatest` 通过 |
| **M3** | 中危 | SSE 推送仅支持单进程内存广播且缺少连接限流与背压保护 | T53 | `backend/internal/cache/cache.go` 新增 Pub/Sub 通道；`backend/internal/handler/ext_t46_sse_push.go` 接入跨实例广播、连接上限与背压淘汰 | `cache_test.go`、`ext_t53_cache_sse_test.go` 通过 |
| **M4** | 中危 | 高并发物联网接入耦合在 Go 主进程，鉴权查库、刷盘锁竞争且调度命令易丢 | T54 | 新建独立 Rust 工作区 `iot-platform/`（`core`、`protocols`、`storage`、`server`）支持 HJ212/Modbus/SL651/MQTT-HTTP；Go 侧 `ext_iot_auth.go` 缓存化与无锁刷盘，`ext_dispatch_cmd.go` 命令持久化，并完成 `docker-compose.yml` `iot` profile 集成 | Rust `crates/server/tests/integration.rs` 及 Go `ext_iot_auth_test.go`、`ext_dispatch_cmd_test.go` 通过；CI 新增 `iot-rust-verify` |
| **M5** | 中危 | 数据中台缺乏真实数仓分层与幂等 ELT，驾驶舱/上报/双碳依赖静态或实时拼装 | T55 / T56 | 新增 `backend/internal/dataplatform/`（`models.go`、`elt.go`、`quality.go`、`reader.go`）建立 `dwd_*`→`dws_*`→`ads_*` 与 `dp_elt_runs`；`ext_dp_elt.go` 提供 ELT 控制 API 与调度；完成驾驶舱、三部委上报、双碳、预算成本等 ADS 切库 | `dataplatform_test.go`、`ext_dp_elt_test.go` 及真实 MySQL 用例 `TestMySQLDataPlatformELTIdempotent` 通过 |
| **M6** | 中危 | 前端将 JWT 写入 `localStorage`（`sw_token`）并通过 URL query 传递瓦片令牌 | T56 | `handler.go` 登录下发 `sw_session` HttpOnly Cookie（`SameSite=Lax`、`auto/true/false` Secure 策略），登出清除 Cookie 并吊销 `jti`；`middleware.go` 默认关闭瓦片 query token；改造 `frontend/src/api.js`、`useMap3D.js`、`ctx.jsx`、`BizApp.jsx`、`kit.jsx`、`EquipAssetsModal.jsx`、`MobileApp.jsx` 携带同源凭据 | `ext_t56_auth_cookie_test.go`、`frontend/scripts/t29/T56-COOKIE-AUTH.check.mjs`、`TestMySQLCookieAuthRevokeAndMaxBody` 通过 |
| **M7** | 中危 | 生产 CORS 配置过宽，且缺少全局 HTTP 请求体大小上限保护 | T53 / T56 | `middleware.go` 实现 `CORSWithOrigins` 与 `MaxBodySize(defaultBytes, uploadBytes)`（非上传 10MB、上传 50MB）；`backend/cmd/server/main.go` 全局挂载 `MaxBodySize`；更新 `config.go` 与 `deploy/.env.example` | `config_test.go`、`middleware_test.go`、`TestMySQLCookieAuthRevokeAndMaxBody`（>10MB 返回 413）通过 |
| **M8** | 中危 | 缺乏版本化 SQL 迁移体系与热点复合索引，DDL 散落启动期 `AutoMigrate` | T56 | 新增 `backend/internal/migrate/migrate.go`（SHA-256 防篡改校验、`@dialect`/`@require-table`/`@require-column` 指令）、`backend/migrations/0001–0003`、`backend/cmd/migrate/main.go` 与只读状态接口 `ext_t56_schema_api.go` | `migrate_test.go`、`ext_t56_schema_api_test.go`、`TestMySQLMigrateAndIndexes` 通过 |
| **M9** | 中危 | `handler` 单包巨石缺乏共享底座与架构退化约束 | T56 | 新增 `backend/internal/httputil/`（`math.go`、`scope.go`、`actor.go`）、`backend/internal/testutil/`、`common_helpers.go`、`docs/architecture/handler-modularization.md` 与 AST 棘轮 `ext_t56_arch_guard_test.go` | `httputil_test.go`、`testutil_test.go`、`ext_t56_arch_guard_test.go` 通过 |
| **M10** | 中危 | 缺乏真实 MySQL 8.0 端到端集成测试及 CI 自动化门禁（MySQL/Redis/Rust） | T56 | 新增 `backend/internal/integration/mysql_integration_test.go`（5 大真实 MySQL 8.0 集成用例）；升级 `.github/workflows/ci.yml` 增加 `backend-mysql-integration` 与 `iot-rust-verify` 并在 `backend-verify` 增加覆盖率与 `cmd/migrate` 构建 | 默认 `go test ./...` 自动 skip 零报错；CI 启动真实 MySQL 8.0 + Redis 7 执行全套集成验证 |

### 2.3 低危与工程规范问题（L1–L11）

| 编号 | 级别 | 原审计问题摘要 | 闭环阶段 | 关键改动与核心代码路径 | 验证手段与结果 |
| --- | --- | --- | --- | --- | --- |
| **L1** | 低危 | 部分生产文件 `init()` 调用 `log.Fatal` / `os.Exit` 影响启动与单测可靠性 | T53 / T56 | `3ead00c` 消除全部 `init()` 致命退出；`ext_t56_arch_guard_test.go` 新增 `TestArchGuard_NoFatalInInit` 永久锁定为 0 | AST 守护断言命中数 = 0 |
| **L2** | 低危 | 种子初始化大事务耗时过长，阻塞健康检查与服务启动就绪 | T53 | `backend/internal/seed/seed.go` 拆分阶段事务；`backend/cmd/server/main.go` 实现快就绪与 `readyz` 探针 | `seed_test.go` 通过 |
| **L3** | 低危 | 双份 Nginx 配置缺少安全响应头且未针对 SSE/瓦片路径做日志与缓冲治理 | T53 | 同步加固 `deploy/nginx.conf` 与 `frontend/nginx.conf`（`server_tokens off`、`nosniff`、`SAMEORIGIN`、`Referrer-Policy`、`Permissions-Policy`，`/api/tiles/` 禁访问日志，SSE 关闭缓冲，透传真实 `X-Real-IP`） | 双份配置结构核对一致 |
| **L4** | 低危 | 地图瓦片代理缺少并发合并（singleflight）与缓存淘汰上限 | T53 | `backend/internal/handler/ext_map.go` 新增并发请求合并与缓存淘汰策略 | `ext_map_test.go` 通过 |
| **L5** | 低危 | 前端初始化失败缺乏可见错误提示，静默失败影响排查 | T53 | `frontend/src/ctx.jsx` 完善初始化异常捕获与用户可见错误提示 | 前端构建与源码检查通过 |
| **L6** | 低危 | 历史废弃路由未返回显式弃用提示响应头 | T53 | `3ead00c` 对废弃接口（含 `ext_data.go` 等）补充弃用响应头 | 对应单测通过 |
| **L7** | 低危 | 业务写操作与敏感失败事件缺少统一结构化审计留痕（且需禁止落盘口令/令牌） | T52 | `ext_biz.go` 与 `handler.go` 统一 `recordAudit` / `recordAuditWithUser`，覆盖登录成功/失败/锁定、登出与 AI 限流 | `ext_t52_security_test.go` 通过 |
| **L8** | 低危 | `ts/tdengine.go` 与 `ts/ts.go` 存在冗余死代码与旧聚合分支 | T53 | `9d96f2e` 清理死代码并统一 `ts.Store` / `ts.MultiSeriesStore` 抽象 | `ts_test.go` 通过 |
| **L9** | 低危 | 各测试文件重复手写 SQLite URI 拼接与 `AutoMigrate`，存在命名冲突或连接泄漏 | T56 | 新增 `backend/internal/testutil/testutil.go` 提供 `OpenMemorySQLite`、`OpenTestMySQL`、`SeedBasicFixture`、`DoJSON` | `testutil_test.go` 通过 |
| **L10** | 低危 | 多个 `ext_*.go` 重复复制数值舍入函数且缺少 `NaN`/`Inf`/除零防护 | T56 | `backend/internal/httputil/math.go` 统一 `Round*`/`Clamp`/`SafeDiv`/`Pct`；`ext_cockpit.go`、`ext_equipment.go` 改为委托调用；AST 棘轮锁定天花板 52（只许减不许增） | `httputil_test.go`、`TestArchGuard_RoundFuncRatchet` 通过 |
| **L11** | 低危 | 缺失成体系的模块化拆分规范、环境变量模板与整改验收记录 | T52–T56 | 补全 `deploy/.env.example`、`docs/architecture/handler-modularization.md`、`iot-platform/README.md` 及本文档 `docs/audit-remediation-summary.md` | 文档与实际代码路径逐项核对一致 |

## 3. 演进后系统架构图

```mermaid
flowchart LR
    Browser["前端 Web / 移动 H5\n(HttpOnly Cookie: sw_session)"] --> Nginx["Nginx 反向代理\n(安全头 / SSE 无缓冲 / 瓦片禁日志 / 50MB 上限)"]
    Nginx --> GoAPI["Go 主平台服务\n(MaxBodySize / RBAC / Cookie 鉴权 / 审计)"]
    GoAPI --> Redis["Redis 7\n(热缓存 / JWT 黑名单 / 限流 / PubSub / ELT 锁)"]
    GoAPI --> MySQL["MySQL 8.0 主库\n(版本化 SQL 迁移 / 热点复合索引)"]
    MySQL --> DW["数据中台数仓\n(ODS → DWD → DWS → ADS)"]
    DW --> GoAPI
    Devices["现场设备与网关\n(HJ212 / Modbus / SL651 / MQTT-HTTP)"] --> RustIoT["独立 Rust IoT 平台\n(sw-iot-server / sw-iot-storage)"]
    RustIoT --> Redis
    RustIoT --> MySQL
    GoAPI --> RustIoT
```

## 4. 后续工程守则

1. **遵循 `handler` 模块化棘轮约束**（见 [handler-modularization.md](./architecture/handler-modularization.md)）：
   - `init()` 中严禁出现 `log.Fatal`、`log.Fatalf`、`os.Exit`（永久上限 `0`）。
   - `internal/handler` 生产文件中的 `AutoMigrate(...)` 调用总数不得超过棘轮天花板 **`130`**（只许减不许增）。
   - 重复数值舍入函数定义不得超过棘轮天花板 **`52`**（只许减不许增），新增代码一律复用 `internal/httputil`。
2. **严禁绕过 `DemoSeedEnabled()` 守卫**：
   - 所有演示造数、样本填充、校准接口必须在入口校验 `h.DemoSeedEnabled()`，确保生产环境 `SW_SEED_DEMO=false` 下零演示数据写入。
3. **SQL 迁移只追加、严禁篡改历史脚本**：
   - 所有新增表结构、列与复合索引变更必须追加写入 `backend/migrations/<version>_<name>.sql`，已发布脚本禁止修改（`migrate.Run` 与 `migrate.Verify` 会强制校对 SHA-256）。
   - 发布与 CI 需构建并支持 `backend/cmd/migrate` 独立迁移入口，业务只读状态查询走 `GET /api/biz/data/schema/migrations`。
4. **CI 门禁强制通过**：
   - 后端：`backend-verify`（`go vet`、`go test -cover ./...`、`go build ./...`、`go build ./cmd/migrate`）与 `backend-mysql-integration`（真实 MySQL 8.0 + Redis 7）。
   - 前端：`frontend-verify`（源码检查、构建、产物检查及全部 `*.check.mjs` / `*.test.mjs`，包含 `T56-COOKIE-AUTH` 静态检查）。
   - 物联网平台：`iot-rust-verify`（`cargo test --workspace` 与 `cargo clippy --workspace --all-targets -- -D warnings`）。
5. **会话与密钥底线**：
   - 前端禁止重新引入 `localStorage` 持久化 JWT（`sw_token`）或 URL query 令牌；所有同源 API 与瓦片请求必须依赖 HttpOnly Cookie。
   - 严禁向仓库提交任何真实生产口令、JWT 密钥或数据库连接串。

## 5. T57 生产加固与工程减重

在完成 26/26 审计整改闭环后，T57 围绕可观测性、安全防泄漏、代码减重与端到端守护开展进一步生产加固：

- **敏感 Query 日志脱敏中间件**：新增 `backend/internal/middleware/logger.go`（`SanitizeQueryPath`、`SanitizedLogger`、`SanitizedLoggerWithWriter`），在 `backend/cmd/server/main.go` 替换默认 `gin.Logger()`，对 `token`/`access_token`/`password`/`secret`/`api_key`/`cookie`/`session`/`sig` 等 17 类敏感查询参数（含大小写混合、URL 编码与异常分隔符兜底）直出 `[REDACTED]`，同时保留普通业务参数与 Gin 标准日志格式。
- **运行态可观测诊断 API**：新增只读接口 `GET /api/biz/data/runtime/health`（`backend/internal/handler/ext_t57_runtime_api.go`），受 `data` 菜单权限保护，零 `AutoMigrate`、零敏感字段输出，返回 Go 运行时内存与协程指标、数据库连接池统计、缓存模式、SQL 迁移版本与最新 `dp_elt_runs` 摘要。
- **前端数据中台状态 UI 闭环**：前端数据中台视图接入真实 ELT 执行状态、版本化 SQL 迁移状态及物联引擎运行态展示，形成可观测闭环。
- **领域子包拆分试点**：抽离首个独立领域子包 `internal/domain/publicopen`，推进 `handler` 单包渐进式模块化治理。
- **数值舍入重复代码清理**：彻底删除 40 个重复私有舍入函数并将 2 个跨文件引用函数改为 `httputil.Round` 薄转发（共替换 1,366 处调用），AST 棘轮基线由 `52` 下调至 `12`（降幅 `76.9%`）。
- **自动化守护脚本**：新增 `scripts/e2e_platform_guard.py`，固化关键接口、权限与运行态回归检查。
