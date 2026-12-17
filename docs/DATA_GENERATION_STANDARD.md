# 智慧水务行业数据生成与校准标准规范（Data Generation Standard v1.0）

> **文档定位**：本规范系统定义智慧水务 AI 综合管控与数字孪生平台的**全业务演示数据生成、物理守恒校验、国标口径对齐与跨城市迁移标准**。  
> **适用对象**：水务行业数据工程师、方案售前/交付人员，以及需要为本项目或新城市生成合规、高可信水务测试/演示数据的 AI 编程代理。

---

## 一、总体原则与不可逾越的红线

任何人在二次开发或让 AI 生成/替换本平台数据时，必须严格遵守以下 **6 条红线**：

1. **演示与生产物理隔离（`SW_SEED_DEMO` 门控）**
   - 全部造数与保活引擎（`seed.Run`、`PolishCockpitDemoData`、`PolishSupplyDemoData`、`PolishDrainageDemoData`、`PolishHydroDemoData`、`PolishIotOverviewDemoData` 及对应心跳协程）**仅允许在 `SW_SEED_DEMO=true` 时触发**。
   - 当 `SW_SEED_DEMO=false` 或接入真实空生产库时，后端只执行表结构自动迁移（`AutoMigrate`），**严禁写入任何演示资产或伪造读数**。
2. **空库禁止伪造与跨点插值红线**
   - 所有实测类 API 在数据库无有效记录、测点离线、质控码非正常（`q != 0`）或超出鲜度窗口时，必须返回 `null` / 缺测状态（前端展示“无数据 / 待接入”）。
   - 严禁在读取层（Handler）用 `rand` 现场造数、严禁拿相邻站点均值回填缺失站点。所有演示数值必须先幂等落库，再由统一读接口读取（全套 `TestT29*` 单测已强制锁死此契约）。
3. **来源与演示标识显式透传**
   - 计量台账与序列数据必须显式区分 `source`（如 `measured`、`derived_topology`、`demo_seed`）与 `isDemo` 布尔标识；前端 `t29supfScalar` 标量契约要求实测序列携带 `source="measured", isDemo=false, q=0, state="measured"`，演示口径必须明确标注，不计入客户真实已实现收益。
4. **物理守恒与行业国标对齐**
   - 任何水量、电耗、药耗、漏损、水质与水位数据必须满足物理守恒方程与国家/行业标准区间，杜绝“出水高于进水”“产销差小于物理漏损”“MNF 不等于合法夜间用水加净暗漏”等低级反常识数据。
5. **确定性与幂等可重入**
   - 所有造数算法必须使用**固定随机种子**（如 `rand.NewSource(2026)`）或基于 `(plantID, timestamp, channel)` 的确定性哈希噪声（`stableNoise`），配合 `UNIQUE INDEX` + `ON CONFLICT / ON DUPLICATE KEY UPDATE` 实现任意次重启幂等不翻倍。
6. **严禁真实敏感信息入库**
   - 演示厂站名称、地址、人员姓名、联系方式、坐标均须脱敏虚构；IoT 设备密钥、MQTT 凭据严禁硬编码于代码或模板。

---

## 二、通用组织架构、权限与时空基线

### 2.1 三级组织树与 `Path` 权限隔离（`orgs` / `plants`）

平台采用 **`集团（group）→ 区域公司（region）→ 厂站（plant）`** 三级树形组织，所有业务表通过 `org_path`（形如 `/1/2/5/`）或 `plant_id` 实现行级数据权限隔离：

- **集团层**：1 家演示集团（示例：`G-SZ` / 苏水环境集团（演示）），中心坐标 `(120.62, 31.30)`；
- **区域层**：建议 3~5 个区域公司（示例：`R-GS` 姑苏-相城区域、`R-YQ` 园区-吴中区域、`R-WJ` 吴江-高新区域），用于支撑区域驾驶舱横向对比与水量平衡下钻；
- **厂站层**：建议 6~12 座代表性厂站（示例 8 座），覆盖不同设计规模（`5 ~ 20 万 m³/d`）与多工艺路线，保证对标考核与排名榜单具备真实梯度。

### 2.2 标准四角色权限模型（`roles` / `users`）

| 角色代码 | 典型岗位 | 绑定层级 | 权限范围 |
| :--- | :--- | :--- | :--- |
| `admin` | 系统管理员 | 集团根 | `*`（含系统配置、IoT 凭据轮换） |
| `group_mgr` | 集团调度 / 区域经理 | 集团或区域 | `nav.*,workorder.create,workorder.approve,ai.use,report.save` |
| `plant_mgr` | 厂长 | 单厂 | `nav.*,workorder.create,workorder.approve,control.issue,ai.use,report.save` |
| `operator` | 运行班组 | 单厂 | `nav.wwtp,workorder.create,workorder.handle,ai.use` |

### 2.3 时区与时间窗口规范

- 业务统计口径统一采用 **`Asia/Shanghai`（UTC+8）**，日界线为 `00:00:00`；
- 历史运行指标至少覆盖 **近 30 天（720 小时）**，确保“今日 / 昨日 / 近 7 日 / 近 30 日 / 同比环比”无空桶；
- 演示环境下由轻量后台协程每 **4 ~ 5 分钟**刷新实时表时间戳（滚动时间窗而非重写业务曲线），防止超过 15 分钟鲜度门控。

---

## 三、六大专业业务板块数据生成标准

### 3.1 整合驾驶舱与污水处理厂（`backend/internal/seed` + `ext_cockpit_biz_polish.go`）

**参考国标与行标**：《城镇污水处理厂污染物排放标准》（GB 18918-2002）、地方特别排放限值（COD≤30、NH3-N≤1.5、TN≤10、TP≤0.3 mg/L）、《机械振动 工业机器的测量与评定》（ISO 10816-3 / GB/T 6075.3）。

#### 1. 污水厂 30 天小时运行曲线（`metric_points`，16 项核心指标）
- **小时水量（`inflow`，m³/h）**：
  $$\text{inflow}(t) = \frac{\text{Capacity} \times 10000}{24} \times \Big(d_{\text{week}} + 0.045 \sin\big(\frac{2\pi h}{24}\big) + 0.018 \cdot \varepsilon\Big)$$
  - 工作日负荷系数 $d_{\text{week}} = 0.875$，周末 $0.85$；日均负荷率保持在 `82% ~ 95%` 健康区间。
- **进水水质物理关联**：
  - `cod_in`：$300 \pm 18\text{ mg/L}$；`bod_in` = $0.48 \times \text{cod\_in}$（B/C 比 0.48 符合典型市政污水特征）；
  - `nh3_in`：$31 \pm 2.4\text{ mg/L}$；`tn_in` = $1.35 \times \text{nh3\_in}$；`tp_in`：$4.0 \pm 0.3\text{ mg/L}$。
- **出水水质（按工艺差异化达标）**：
  - 常规深度处理工艺：`cod_out` $14 \pm 2\text{ mg/L}$、`nh3_out` $0.34 \pm 0.08\text{ mg/L}$；
  - `MBR` 膜工艺出水水质更优：`cod_out` $10.8 \pm 0.6\text{ mg/L}$、`nh3_out` $0.24 \pm 0.05\text{ mg/L}$；
  - `tn_out`：$6.5 \pm 0.5\text{ mg/L}$（限值 10）；`tp_out`：$0.12 \pm 0.025\text{ mg/L}$（限值 0.3）；
  - 工艺控制参数：`do_avg` $2.0 \pm 0.2\text{ mg/L}$、`mlss` $4000 \pm 250\text{ mg/L}$。
- **四工艺吨水电耗与药耗梯度（核心对标基准）**：

| 工艺路线 | 吨水电耗基准（`kWh/m³`） | 吨水综合药耗基准（`g/m³`） | 工艺特征说明 |
| :--- | :---: | :---: | :--- |
| **好氧颗粒污泥（AGS）** | `0.212` | `30` | 无需二沉池与大回流，能耗最优 |
| **改良 AAO + 深度处理（大厂 ≥10 万吨）** | `0.249` | `33` | 规模效应显著，行业主流基准 |
| **MBBR / IFAS** | `0.252` | `32` | 填料流化略增能耗，抗冲击强 |
| **改良 AAO + 深度处理（小厂 <10 万吨）** | `0.297` | `36` | 单位泵效与曝气效率略低于大厂 |
| **AAO + MBR** | `0.315` | `31` | 膜抽吸与膜擦洗鼓风推高吨水电耗，但出水水质最优 |

- **药耗与污泥守恒**：
  - `power` = $\text{inflow} \times \text{kwhRate} \times \text{dayWave}$（$\pm 3\%$ 日际自然波动）；
  - `pac`（除磷剂，kg）= $\text{inflow} \times \text{drugRate} \times \text{drugWave} / 1000 \times 0.38$；
  - `carbon`（碳源，kg）= $\text{inflow} \times \text{drugRate} \times \text{drugWave} / 1000 \times 0.62$；
  - `sludge`（脱水泥饼 80% 含水率，t）= $\text{inflow} \times 0.00072$（折合每万吨水产湿泥 `7.2 t`）。

#### 2. 设备健康度与双重预防闭环
- **设备点检分类**：旋转机械（风机、水泵、离心机）按 `ISO 10816-3` 第 1 组（`>300 kW`）、第 2 组（`15~300 kW`）及小功率（`<15 kW`）评估振动速度（mm/s）与轴承温升；非旋转设备（格栅、阀门、仪表、加药箱）改用电流/行程/校准漂移评估，**禁止对静态池体或阀门套用振动标准**；
- **告警与隐患合理密度**：全集团保持 **~20~30 条未关闭告警**（避免 0 告警失真或上千条红屏失控），安全隐患保持 **2~4 项逾期督办** 支撑闭环演示，且告警与工单通过显式关联外键绑定。

---

### 3.2 供水全链与 CJJ 92-2016 水平衡（`ext_supply_polish.go`）

**参考国标与行标**：《城镇供水管网漏损控制及评定标准》（CJJ 92-2016）、《二次供水工程技术规程》（CJJ 140-2010）、《生活饮用水卫生标准》（GB 5749-2022）。

#### 1. 水厂日计量与 CJJ 92 水平衡（`sup_daily_meters`，8 水厂 × 30 天 = 240 条）
每日每座水厂严格满足 **IWA / CJJ 92 水平衡守恒方程**：
$$\text{供水量 } Q_{\text{sup}} = \text{注册售水量 } Q_{\text{sale}} + \text{免费合法用水 } Q_{\text{free}} + \text{表观漏损 } Q_{\text{app}} + \text{物理漏损 } Q_{\text{real}}$$
- 产销差率：$\text{NRW\%} = \frac{Q_{\text{sup}} - Q_{\text{sale}}}{Q_{\text{sup}}} \times 100\%$（典型合理区间 `10% ~ 16%`）；
- 基本漏损率：$\text{RWL\%} = \frac{Q_{\text{app}} + Q_{\text{real}}}{Q_{\text{sup}}} \times 100\%$；
- 修正漏损率：$\text{RBL\%} = \text{RWL\%} - \text{四项修正之和}$（居民抄表到户率修正 + 单位管长供水量修正 + 年平均供水压力修正 + 冻土/气温修正，总修正量合理区间 `1.0% ~ 3.5%`）；
- CJJ 92 评定等级：`RBL% ≤ 10%` 为一级，`10% < RBL% ≤ 12%` 为二级，`> 12%` 为超标预警；
- 分项电耗守恒：取水电耗 `intake_kwh` + 送水电耗 `delivery_kwh` + 二供泵房电耗 `secondary_kwh`，吨水总电耗落在 `0.26 ~ 0.38 kWh/m³`。

#### 2. 五级 DMA 分区日计量与夜间最小流量（`sup_dma_daily_meters`，39 DMA × 30 天 = 1,170 条）
每个 DMA 分区每日强制满足 **MNF 物理分解守恒**：
$$\text{MNF}\ (\text{m}^3/\text{h}) = \text{合法夜间用水}\ (\text{NightLegit}) + \text{净暗漏量}\ (\text{NetLeak})$$
- **ILI（基础设施漏损指数）**：$\text{ILI} = \text{CARL} / \text{UARL}$，优秀区 `1.0 ~ 1.8`、良好区 `1.8 ~ 3.0`、重点治理区 `3.0 ~ 5.5`；
- **管网压力达标**：市政管网服务压力维持在 `0.24 ~ 0.42 MPa`（满足国家最低 `0.14 MPa` 且防超压爆管），末梢低压力预警点占比 `3% ~ 8%`；
- **噪声记录仪关联**：`noise_suspects ≤ noise_sensors`，仅在 `MnfOver=true` 或 `NetLeak` 偏高的 DMA 触发疑似漏点。

#### 3. 二次供水、全流程水质与农村供水
- **二次供水（CJJ 140）**：每座泵房具备水箱液位、进水/出水压力、变频频率、浊度/余氯四遥绑定；根据供水楼层/扬程区分差异化吨水电耗（`0.18 ~ 0.34 kWh/m³`）；水泵 Q-H 工况点位于高效区附近；
- **全流程水质（GB 5749-2022）**：严守 **四级余氯沿程衰减物理包络**：
  - 出厂水：`0.45 ~ 0.75 mg/L`（国标 ≥ 0.3 mg/L，≤ 2.0 mg/L）；
  - 管网中段：`0.25 ~ 0.45 mg/L`；
  - 二次供水箱：`0.15 ~ 0.32 mg/L`；
  - 管网末梢：`0.08 ~ 0.22 mg/L`（国标 ≥ 0.05 mg/L）；
  - 出厂水浑浊度 `0.12 ~ 0.35 NTU`（远优于国标 1.0 NTU 限值）；
- **农村供水**：32 座农村单村/联村水站全部绑定 `iot_device`（`target_type='sup_rural_station'`、`iot_code LIKE 'supdemo:%'`、`point_id >= 900000000`），真实体现总分表差与管网运行率。

---

### 3.3 排水防汛与农村污水（`ext_drainage_polish.go`）

**参考国标与行标**：《地表水环境质量标准》（GB 3838-2002）、《城镇排水管渠与泵站运行、维护及安全技术规程》（CJJ 68）、地方农村生活污水处理设施水污染物排放标准（如 DB32/3462）。

- **管网与检查井**：保持上游管径 ≤ 下游管径、埋深与底标高顺坡递减（无倒坡）；晴天管网充满度 `25% ~ 55%`，降雨推演时随雨强（mm/h）按水力学公式递增并触发溢流/内涝告警；
- **排口与河道断面（`dr_river_readings`）**：保留完整 7 日曲线形态，按 GB 3838 III/IV 类目标限值（如 DO ≥ 5.0 / 3.0 mg/L、氨氮 ≤ 1.0 / 1.5 mg/L、COD ≤ 20 / 30 mg/L）构造达标与少数超标预警断面（便于溯源联动），保活时以 `DATE_ADD` 整体平移最新点至当前时间；
- **泵站、调蓄池与内涝点（`dr_waterlog_readings`）**：晴天基准积水深度 `0 cm`（热备状态），仅在激活降雨推演或演练场次时动态演进积水深度、顶托水位与泵站启停曲线；演示签到/演练事件显式标记 `isDemo=true`，不混入真实预警统计；
- **农村污水（三率考核）**：运行率、达标率、在线率按站台账统计，运行中站点保持实时心跳并定期写入有效抽检记录。

---

### 3.4 水利水雨情与防汛调度（`ext_hydro_polish.go`）

**参考国标与行标**：《水文情报预报规范》（GB/T 22482）、《水库大坝安全监测技术规范》（SL 551）。

四张专用演示校准表（仅 `SW_SEED_DEMO=true` 写入，空库保持空）：
1. **`hyd_demo_rain_hourly`（24h 实况小时雨量）**：常态晴天/零星阵雨基准，部分站点尾部 4 小时出现轻度阵雨（单站 24h 累计 `0 ~ 5.8 mm`），面雨量温和可控，同时为前端 24h 曲线提供真实非零轮廓；
2. **`hyd_demo_forecast_24h`（未来 24h 气象预报雨量）**：与实况无缝衔接的 24 小时逐时预报序列；
3. **`hyd_demo_heartbeats`（三道防线到报心跳）**：
   - 水文/雨量站（`kind='station'`）：默认 **37/39 在线（到报率 94.9%）**，保留 2 座离线站用于检验缺报告警；
   - 工程安全监测点（`kind='safety_point'`）：默认 **50/52 在线（到报率 96.2%）**，覆盖渗压、位移、倾角等大坝安全测点；
4. **`hyd_demo_asset_readings`（水库/堤防/闸泵实时读数）**：
   - **水库**：`HydReservoir.Rise` 单位为 `m/mm`（每毫米流域面雨量对应库水位涨幅，典型 `0.008 ~ 0.025 m/mm`），晴天基准默认 **10 座低于汛限水位 + 2 座轻微超汛限（+0.05 ~ +0.18 m）**，形成自然防汛关注点；
   - **复式堤防**：实时水位 < 警戒水位 < 保证水位 < 堤顶高程，满足严格单调关系；
   - **生态调度闸泵**：常规常态 **4/16 开启**（生态补水/活水循环），其余热备待命。

---

### 3.5 物联网采集三率与保活协议（`ext_iot_demo_keepalive.go`）

物联网实时数据必须严格遵守以下五表联动与鲜度协议：

| 表名 | 职责与核心约束 |
| :--- | :--- |
| `iot_product` | 物模型产品定义（按 `category`: `supply`/`drainage`/`wwtp`/`hydro`/`rural` 分类，主键字段 `key`） |
| `iot_property` | 物模型属性与采样周期 `sample_sec`（典型 `60s` / `300s`） |
| `iot_device` | 网关/终端设备台账；`target_type` 必须为 **`varchar(32)`**（容纳 `sup_rural_station` 等长标识）；HMAC 鉴权密钥存 SHA-256 摘要，不存明文 |
| `iot_bind` | 设备属性 `(iot_code, prop_code)` 与业务监测点 `point_id` 的显式映射 |
| `iot_point_latest` | 最新遥测快照；读接口鲜度门控：`source='mqtt'` AND `q=0` AND `now - recv_ts <= max(15m, 3 * sample_sec)` |
| `iot_stats_hour` | 当日逐时采集统计：`expected = elapsed / sample_sec`、`received = expected × 98.2%`、`valid = received × 99.1%`（每 5 分钟保活刷新） |
| `iot_adapter` | 协议网关（MQTT / Modbus / SL651 / HJ212）状态与毫秒级延迟心跳 |

**质控码（`q`）标准定义**：`0` = 正常有效；`1` = 超量程；`2` = 恒值死数；`3` = 突变异常；`4` = 人工维护/标定；`5` = 设备故障/离线。

---

### 3.6 AI 中枢与视觉/预测回测数据

- **视觉算法四大水务场景**：安全合规（安全帽/反光衣/区域闯入）、工艺异常（曝气池异常泡沫/二沉池漂泥）、水体河道（排口异常色度/河道漂浮物）、管网检测（CCTV 错口/破裂/沉积缺陷）；每类场景具备置信度 `0.82 ~ 0.98`、抓拍时间戳与工单转派闭环；
- **预测优化**：展示 **72h 实测历史 + 24h AI 预测区间**，附带 MAPE（典型 `3.2% ~ 6.8%`）与精确曝气/加药节能核算（严格按工艺电耗占比与 DO 设定值下降幅度可解释计算，不虚报夸大节能量）。

---

## 四、跨数据库方言与性能硬约束

本平台生产环境运行在 **MySQL 8.0**，单元测试运行在 **SQLite**，任何新增造数或保活 SQL 必须满足双库兼容：

1. **MySQL 唯一索引字符串列必须显式指定 `size`**（如 `gorm:"size:32;uniqueIndex:..."`），否则 MySQL 报错 `BLOB/TEXT column used in key specification without a key length`；
2. **保留字列名必须转义**：如 `iot_product` 的 `` `key` ``、`monitor_points` 的 `` `limit` ``（MySQL 用反引号，SQLite 用双引号）；
3. **大表时间滚动禁止 GORM `Save(&allRows)`**：超过 10,000 行会触发 MySQL `65,535` 占位符上限；MySQL 分支必须使用单条 `UPDATE ... SET ts = DATE_ADD(ts, INTERVAL ? SECOND)`；
4. **Upsert 聚合函数分流**：SQLite 使用 `MAX(col, excluded.col)`，MySQL 分支必须改用 `GREATEST(col, VALUES(col))`。

---

## 五、给 AI 的「一键换城市 / 换水务集团」迁移造数 SOP

当别人拿到本仓库并希望把默认演示城市（苏州）切换为**另一座城市或自己的水务集团**（例如「XX 市水务集团」）时，AI 可严格按以下 6 步完成低风险迁移：

1. **替换组织树与厂站台账**：修改 `backend/internal/seed/seed.go` 中的 `grp`、`regions`、`plants`（名称、行政区、经纬度、设计规模 `Capacity`、工艺路线 `Process`、排放标准、污泥路线）及演示账号中文显示名；
2. **对齐地理坐标边界**：更新前端地图默认中心点与缩放级别，确保所有水厂、泵站、排口、水库、雨量站坐标均落在目标城市实际经纬度包络框内，且河道/管网拓扑保持连续；
3. **按需调整行业参数基准**：若目标城市位于北方/缺水区/高原区，按实际水平调整 `ext_cockpit_biz_polish.go` 中的进水 COD/氨氮浓度、`ext_supply_polish.go` 中的供水规模与 CJJ 92 修正项、`ext_hydro_polish.go` 中的水库特征水位（死水位 < 汛限水位 < 设计洪水位 < 校核洪水位）；
4. **严守全部物理守恒与表契约**：禁止破坏 `MNF = NightLegit + NetLeak`、CJJ 92 水平衡、四级余氯衰减包络、MySQL 8.0 索引键长与空库不造假红线；
5. **全套单测与质检门禁验证**：
   ```bash
   # 后端全量单测（必须 100% 通过）
   cd backend && go vet ./... && go test ./... && go build ./...
   # 前端全量静态契约检查与构建（ECHARTS_IN_INDEX 必须为 0）
   cd frontend && npm ci && npm run check && npm run build && npm run check:dist
   ```
6. **清库重建演示环境验证**：执行 `docker compose down -v && docker compose up -d --build`，确认 `mysql` / `backend` / `web` 三容器全部 `healthy` 且所有页面无控制台报错、无 4xx/5xx。
