# `handler` 模块化拆分与共享底座规范

本文档记录 `backend/internal/handler` 单包巨石的现状基线、目标业务域子包划分、共享工具包（`httputil` / `testutil` / `migrate`）强制规范，以及通过静态棘轮守护推进渐进式拆分的实施路线。

## 1. 现状基线

截至 T56 轨道 2 启动时（含 `common_helpers.go` 之前的基线统计）：

| 维度 | 统计值 | 说明 |
| --- | --- | --- |
| 生产源文件 | **173** 个 | `internal/handler/*.go`（不含 `*_test.go`），总计 **184,993** 行（接入 `common_helpers.go` 后为 174 个文件、185,050 行） |
| 测试源文件 | **154** 个 | `internal/handler/*_test.go`，总计 **55,498** 行 |
| 显式 `TableName()` 业务表 | **348** 张 | 分散在各 `ext_*.go` 文件中（另含 `internal/model` 下的核心表） |
| `AutoMigrate(...)` 调用 | **130** 处 | 散落于 `init()` / 路由注册回调及业务方法内，导致启动期 DDL 与测试耦合 |
| 重复数值舍入函数 | **12** 个 | T57 已从 **52** 个压降至 **12** 个（降幅 76.9%）：删除 40 个私有重复函数，保留 10 个被 `*_test.go` 直接引用的函数与 2 个被白名单外文件引用的薄转发包装（`dataRound` / `ruralRound`） |
| `init()` 中 `log.Fatal`/`os.Exit` | **0** 处 | 已由静态守护测试永久锁定为 0 |

主要痛点：
1. **编译与认知成本高**：单包 18 万+ 行导致全量分析与定位耦合困难，IDE 与 code review 噪音大。
2. **重复轮子普遍**：数值舍入、厂站权限过滤、操作者解析、分页参数归一化、缓存键拼接在多个 `ext_*.go` 内各自实现，边界处理不一致（如缺失 `NaN`/`Inf` 防护或空 `plantIDs` 越权风险）。
3. **测试初始化分散**：大量 `*_test.go` 各自手写 SQLite URI 拼接与 `AutoMigrate`，易出现命名冲突、连接泄漏或忘记关闭 `*sql.DB`。
4. **DDL 散落运行时**：`AutoMigrate()` 分散在业务 handler 中，真实 MySQL 8.0 环境下难以审计、版本化与回滚。
5. **慢 SQL 缺乏缓存保护**：例如 `ext_cockpit_t25.go` 中 `ckValidRates` 在真实 MySQL 8.0 实测重复触发 300–450ms 聚合查询，T56 已接入 `dash:ck:valid_rates:*` 30s 缓存治理。

## 2. 目标业务域子包划分

后续新建与迁移代码按以下核心业务域子包逐步收敛（`internal/handler` 仅保留路由装配、薄适配层与跨模块入口）：

| 目标子包 | 职责范围 | 现状估算（按文件名归类） |
| --- | --- | --- |
| `internal/domain/cockpit` | 集团/区域综合驾驶舱、数字孪生一张图、值班简报、调度指令大屏 | 18 个文件 / ~19,159 行 |
| `internal/domain/supply` | 供水生产、DMA 漏损、CIS 抄表营收、供水管网 GIS、农污运维 | 18 个文件 / ~27,421 行 |
| `internal/domain/drainage` | 排水管网、泵站调度、防汛排涝、雨污混接与溢流管控 | 15 个文件 / ~17,995 行 |
| `internal/domain/wwtp` | 污水处理工艺、污泥/药剂、再生水、碳核算、排污许可、化验室 | 11 个文件 / ~20,565 行 |
| `internal/domain/hydro` | 河湖长制、闸坝联合调度、流域水资源、水库防洪 | 15 个文件 / ~11,683 行 |
| `internal/domain/ai` | 跨域智能问答、大模型协同、知识库 RAG、预警诊断代理 | 4 个文件 / ~2,971 行 |
| `internal/domain/dataplatform` | 数据中台、指标语义层、ELT/ADS 汇算、政企报表与考核评价 | 10 个文件 / ~7,486 行 |
| `internal/domain/iot` | IoT 网关、MQTT/Modbus 接入、测点与视频联动、时序与设备模型 | 17 个文件 / ~15,136 行 |
| `internal/domain/publicopen` | 免登录公众服务安全原语（滑动窗口限流、请求体限制、手机号后四位常量时间核验与脱敏） | **已于 T57 抽离首个领域子包**（`limiter.go` + `limiter_test.go`） |
| `internal/domain/biz` | 资产台账 EAM、供应链 SCM、预算合同 PPP、安全 HSE/ESG、外勤移动作业与公众服务后台 | 31 个文件 / ~40,208 行 |

> 说明：其余约 35 个公共基础文件（鉴权、组织树、导航、通用底座、未归类扩展）保留在 `internal/handler` 核心或逐步下沉至共享底座。

## 3. 共享底座强制规范

### 3.1 `internal/httputil`（数值、权限与分页）

所有新增或重构代码必须优先复用 `swplatform/internal/httputil`，禁止再编写私有重复轮子：

- **数值计算**（`math.go`）：
  - `Round(v, places)` / `Round1` / `Round2` / `Round3` / `Round4`：内置 `NaN`/`Inf` 返回 `0`、`places <= 0` 取整与 `-0` 归一化。
  - `Clamp(v, min, max)`：区间截断，防止 `NaN` 透传。
  - `SafeDiv(num, den)` 与 `Pct(num, den)`：除零或非有限数安全返回 `0`。
- **数据权限与缓存键**（`scope.go`）：
  - `ApplyPlantScope(db, col, plantIDs)`：`len(plantIDs)==0` 或非法列名强制追加 `1 = 0`（fail-closed 防越权、防 SQL 注入）。
  - `ApplyOrgPrefix(db, col, orgPath)`：`orgPath==""` 或非法列名强制追加 `1 = 0`。
  - `ContainsPlant(plantIDs, id)`：厂站范围归属判断。
  - `SortedPlantKey(plantIDs)`：去重升序拼接后生成稳定缓存键片段（空切片返回 `"none"`）。
  - `ParsePageParams(c, defSize, maxSize)`：统一解析 `page` 与 `pageSize`/`size` 并限制边界。
- **操作者解析**（`actor.go`）：
  - `ResolveActor(db, sc)`：安全处理 `nil` db/sc，从 `users` 表补充 `Username`/`Name`。

`handler` 包内通过 `common_helpers.go` 暴露包级委托别名（`applyPlantScope`、`resolveActor`、`sortedPlantKey`），避免重声明存量 `r1`/`r2`/`round`。存量 `ext_cockpit.go` 中的 `r1`/`r2` 与 `ext_equipment.go` 中的 `round` 已改为直接委托 `httputil`。

### 3.2 `internal/testutil`（统一测试底座）

所有新增单测与集成测试必须复用 `swplatform/internal/testutil`：

- `OpenMemorySQLite(t)`：基于测试名 + 原子序号分配唯一 `mode=memory&cache=shared` URI，自动执行 `model.All()` 迁移并在 `t.Cleanup` 关闭连接。
- `OpenTestMySQL(t)`：读取 `SW_TEST_MYSQL_DSN` 连接测试 MySQL 并配置连接池；未设置环境变量时自动 `t.Skip`，确保离线环境单测全绿。
- `SeedBasicFixture(t, db)`：幂等初始化集团/两厂组织树、`admin`/`operator` 角色、管理员与单厂用户（仅使用非真实占位哈希）以及 2 座污水厂。
- `DoJSON(t, r, method, path, headers, body)`：统一发起 JSON 请求并解码响应体为 `map[string]any`。

### 3.3 `migrate`（数据库迁移治理）

后续新增或修改表结构、索引与字段时：

1. **禁止**在业务 handler 的 `init()`、路由注册或请求路径中新增 `AutoMigrate()` 调用。
2. 统一将 SQL / 版本化迁移脚本沉淀至 `backend/migrations/`，由启动入口或独立迁移命令幂等执行。
3. 存量 130 处 `AutoMigrate()` 调用随业务域子包拆分按批次下沉迁移并同步下调守护测试基线。

## 4. 静态架构守护与渐进迁移路线

`backend/internal/handler/ext_t56_arch_guard_test.go` 使用 `go/parser` + `go/ast` 强制执行三项棘轮守护：

1. **零容忍**：禁止任何 `handler` 生产文件的 `init()` 函数体内出现 `log.Fatal`、`log.Fatalf` 或 `os.Exit`。
2. **`AutoMigrate` 棘轮**：基线天花板锁定为 **130** 处，只许减不许增。
3. **重复舍入函数棘轮**：正则 `^(r[0-9]+|round[0-9]*|[a-zA-Z0-9_]+Round[0-9]*)$` 匹配的函数定义总数基线天花板已于 T57 从 **52** 压降至 **12** 个（降幅 76.9%），只许减不许增。

### 分阶段推进节奏

1. **阶段 A（已完成 / T56 轨道 2）**：落地 `httputil`、`testutil`、`common_helpers.go`、`ckValidRates` 30s 缓存与三项 AST 棘轮守护。
2. **阶段 B（首轮已完成 / T57 轨道 3）**：已抽离首个领域子包 `internal/domain/publicopen`（并发安全滑动窗口限流器、双维度 429 限流中间件、413 请求体限制中间件、恒定时间手机号后四位核验与脱敏，并在 `ext_public_open.go` 仅保留同包历史文件所需的薄转发包装）；清理 35 个生产文件中的重复舍入函数（删除 40 个、将 `dataRound`/`ruralRound` 转为 `httputil.Round` 薄转发，替换 1,366 处调用点），将 `archGuardRoundFuncCeiling` 由 `52` 压降至 `12`（降幅 76.9%）。后续随白名单放开继续收口剩余 12 个函数与慢 SQL 治理。
3. **阶段 C（迁移收口）**：建立 `backend/migrations/` 基线脚本，按业务域逐步迁出 130 处 `AutoMigrate()` 并下调 `archGuardAutoMigrateCeiling`。
4. **阶段 D（域子包拆解）**：继首个子包 `publicopen` 落地后，按独立性由高到低依次迁移 `ai` → `dataplatform` → `hydro` → `iot` → `wwtp` → `drainage` → `supply` → `cockpit` → `biz`，每次迁出一个域并在 `internal/handler` 保留薄路由注册胶水层，确保外部 API 契约零破坏。
