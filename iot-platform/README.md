# 智慧水务独立 Rust 物联网平台（sw-iot-platform）

独立高性能物联网接入与数据清洗服务，负责多协议设备帧解析、HMAC-SHA256 接入鉴权、采样质量判定、设备影子与命令下发通道，并通过 `/internal/v1/*` 内部 HTTP 接口与 Go 主平台协作。

> **默认部署口径**：在 `docker-compose.yml` 中，`iot-platform`、`emqx`、`iot-sim` 均归入 `profiles: ["iot"]`，默认 `docker compose up -d` 不会启动；Go 主平台在未配置 `SW_IOT_PLATFORM_URL` 或平台不可达时，自动平滑降级为内置 Go 物联网模式。

## 一、4-Crate 工作区架构

本工作区统一采用 Rust 2021 edition（`resolver = "2"`），按职责划分为 4 个 Crate：

| Crate | 目录 | 职责说明 |
| --- | --- | --- |
| `sw-iot-core` | `crates/core` | 核心领域模型（`TelemetryPacket`、`QualityCode`、`AuthMode`、`DeviceShadow`、`CommandRequest`、`CommandAck`、`AdapterHeartbeat`）、HMAC-SHA256 设备鉴权与防重放（与 Go `ext_iot_auth.go` 逐字节兼容）、采样质量判定引擎（缺测、超量程、恒值、突变、维护、故障、迟到/时钟偏移）。 |
| `sw-iot-protocols` | `crates/protocols` | 四协议统一解码与应答构建：环保国标 **HJ 212-2017**、水文国标 **SL 651-2014**、**Modbus TCP/RTU**（FC03/FC04）、**MQTT / HTTP JSON** 及适配器心跳。 |
| `sw-iot-storage` | `crates/storage` | 存储适配层：基于 MySQL（`sqlx`）的批量遥测落库、设备元信息与影子持久化，以及基于 Redis 的防重放 nonce 与热点缓存。 |
| `sw-iot-server` | `crates/server` | 可执行服务入口（二进制 `sw-iot-server`）：托管 HJ 212 TCP（`2120`）、SL 651 TCP（`6510`）、MQTT 订阅、HTTP 接入与 `/internal/v1/*` 内部协作接口，以及 `/healthz` 健康探针与 `/metrics` Prometheus 指标端点。 |

### 架构与数据流图

```mermaid
flowchart LR
    subgraph Devices["现场设备与边缘网关"]
        D1["环保在线监测仪<br/>HJ 212-2017 (TCP 2120)"]
        D2["水文遥测终端<br/>SL 651-2014 (TCP 6510)"]
        D3["PLC / 仪表<br/>Modbus TCP/RTU"]
        D4["边缘网关 / iot-sim<br/>MQTT (EMQX 1883) / HTTP JSON"]
    end

    subgraph RustIoT["Rust 物联网平台 (iot-platform)"]
        SRV["sw-iot-server<br/>TCP / MQTT / HTTP 接入与 /internal/v1/*"]
        PRO["sw-iot-protocols<br/>四协议解码与应答"]
        CORE["sw-iot-core<br/>鉴权校验 + 质量判定 + 影子模型"]
        STO["sw-iot-storage<br/>批量落库与缓存适配"]
    end

    subgraph Infra["基础设施与主平台"]
        EMQX["EMQX 5.8"]
        MYSQL["MySQL 8.0"]
        REDIS["Redis 7"]
        GO["Go 主平台 backend<br/>(:8080)"]
        PROM["Prometheus<br/>(抓取 /metrics)"]
    end

    D1 --> SRV
    D2 --> SRV
    D3 --> D4
    D4 --> EMQX
    EMQX --> SRV
    D4 --> SRV
    SRV --> PRO --> CORE --> STO
    STO --> MYSQL
    STO --> REDIS
    GO <-->|"/internal/v1/* (X-Internal-Token)"| SRV
    PROM -->|"GET /metrics"| SRV
```

## 二、与 Go 主平台 `/internal/v1/*` 协作关系

Go 主平台通过 [ext_iot_platform_client.go](../backend/internal/handler/ext_iot_platform_client.go) 与 Rust 平台交互，单次请求超时 `2s`；所有内部请求均携带请求头 `X-Internal-Token: <SW_IOT_INTERNAL_TOKEN>`（令牌非空时附加）。

| 方法与路径 | 调用方 | 用途说明 |
| --- | --- | --- |
| `GET /internal/v1/status` | Go `GET /api/iot/platform/status` | 探活与运行状态查询；不可达或未配置 `SW_IOT_PLATFORM_URL` 时返回 `mode: "embedded-go"`、`connected: false`，平滑降级。 |
| `GET /internal/v1/devices/:code/shadow` | Go 内部调用 | 读取指定设备的影子状态（reported / desired）。 |
| `PUT /internal/v1/devices/:code/desired` | Go 内部调用 | 同步设备期望属性（desired）至 Rust 平台。 |
| `POST /internal/v1/commands` | Go 调度命令下发 | 推送标准化调度命令（`command_id`、`order_id`、`plant_code`、`product_key`、`device_code`、`point_code`、`action`、`parameters`、`timeout_seconds` 等）。 |

## 三、四协议帧样例与因子映射

### 1. HJ 212-2017（环保国标，TCP `2120`）

- **帧结构**：`##` + 4 位十进制数据段长度 + 数据段 + 4 位大写十六进制 CRC-16 + `\r\n`（解码兼容无尾部 `\r\n`）。
- **校验算法**：HJ 212-2017 附录 A CRC-16（初值 `0xFFFF`，循环高字节异或，多项式 `0xA001` 右移 8 次）。
- **时区口径**：`DataTime`（`yyyyMMddHHmmss`）按 `Asia/Shanghai (+08:00)` 解析为 Unix 毫秒。

**合法上行数据帧样例**：

```text
##0184QN=20261220120000001;ST=32;CN=2011;PW=123456;MN=MN-WQ-001;Flag=5;CP=&&DataTime=20261220120000;w01018-Rtd=28.5,w01018-Flag=N;w21003-Rtd=1.2,w21003-Flag=M;w01001-Rtd=7.15,w01001-Flag=F&&1380\r\n
```

**平台应答帧样例（`CN=9014`）**：

```text
##0072QN=20261220120000001;ST=91;CN=9014;PW=123456;MN=MN-WQ-001;Flag=4;CP=&&&&3600\r\n
```

**标准因子编码映射**（未命中因子保留原编码）：

| 原始因子编码 | 映射属性名 | 含义 |
| --- | --- | --- |
| `w01018` | `cod_out` | 出水 COD |
| `w01019` | `cod_in` | 进水 COD |
| `w21003` | `nh3_out` | 出水氨氮 |
| `w21001` | `tn_out` | 出水总氮 |
| `w21011` | `tp_out` | 出水总磷 |
| `w01001` | `ph` | pH |
| `w00000` | `flow` | 流量 |
| `w01009` | `do_avg` | 溶解氧均值 |
| `w01012` | `ss` | 悬浮物 SS |
| `w01003` | `turbidity` | 浊度 |
| `w01010` | `temp` | 水温 |

**因子质控旗标映射**：`M` -> `QualityCode::Maint (5)`；`F` / `D` / `B` / `T` / `S` -> `QualityCode::Fault (6)`；其余旗标不覆盖默认质量位。

### 2. SL 651-2014（水文国标，TCP `6510`）

- **帧结构**：`0x7E 0x7E`（帧头）+ 中心站(1B) + 遥测站 BCD(5B) + 密码(2B) + 功能码(1B，支持 `0x2F` 心跳 / `0x30` 测试报 / `0x32` 定时报 / `0x34` 小时报) + 方向与正文长度(2B，高 4 位 `0x0` 上行 / `0x8` 下行确认) + `STX(0x02)` + 正文 + `ETX(0x03)/ETB(0x05)` + CRC-16/MODBUS(2B，大端)。
- **特殊编码**：BCD 首字节 `0xFF` 表示负数；全 `0xAA` 表示缺测（`None`）；`0xF1 0xF1` 后接 6 字节 BCD 观测时间（按 `+08:00` 解析）；`0xF0 0xF0` 后接 5 字节 BCD 站址引导。

**合法上行定时报（`0x32`）Hex 样例**：

```text
7E 7E 01 00 12 34 56 78 12 34 32 00 1F 02
F1 F1 26 12 20 08 30 00
39 23 FF 01 23 45
20 11 01 23
26 11 AA AA
27 1B 04 56 78
38 12 12 60
03 4C 00
```

解码结果：`station_id="0012345678"`，`water_level=-12.345`，`rain_inst=12.3`，`rain_total=null`，`flow=45.678`，`batt_v=12.60`。

**核心要素映射**：

| 要素标识符 | 映射属性名 | 默认小数位数 | 含义 |
| --- | --- | --- | --- |
| `0x39` | `water_level` | 3 | 河道水位（`0.001 m`） |
| `0x20` | `rain_inst` | 1 | 瞬时降水量（`0.1 mm`） |
| `0x26` | `rain_total` | 1 | 累计降水量（`0.1 mm`） |
| `0x27` | `flow` | 3 | 瞬时流量（`0.001 m³/s`） |
| `0x38` | `batt_v` | 2 | 电源电压（`0.01 V`） |
| 其它 `0xXX` | `el_xx` | 0 | 未映射要素按十六进制保留 |

### 3. Modbus TCP / RTU（FC03 / FC04）

- **功能码**：仅支持读保持寄存器 `0x03` 与读输入寄存器 `0x04`；异常响应（`fc & 0x80 != 0`）返回 `ProtocolError::ModbusException`。
- **校验规则**：TCP 校验 7 字节 MBAP 头、`protocol_id == 0` 及长度一致；RTU 校验末尾 2 字节 CRC-16/MODBUS（**低字节在前**）。
- **数据类型与字节序**：支持 `int16`、`uint16`、`int32`、`uint32`、`float32`；字节序支持 `abcd`、`cdab`、`badc`、`dcba`。
- **工程值换算**：`工程值 = 原始值 * scale + bias`。

**点位映射配置样例（`RegisterPoint`）**：

```json
{
  "offset": 0,
  "code": "flow",
  "reg_type": "float32",
  "byte_order": "abcd",
  "scale": 1.0,
  "bias": 0.0
}
```

**响应帧 Hex 样例**（`flow = 12.5`，IEEE 754 `41 48 00 00`）：

```text
Modbus TCP (FC03): 00 01 00 00 00 07 01 03 04 41 48 00 00
Modbus RTU (FC04): 01 04 04 41 48 00 00 6F AE
```

### 4. MQTT / HTTP JSON

- **标准遥测主题**：`sw/v1/{plantCode}/{productKey}/{deviceCode}/telemetry`
- **适配器心跳主题**：`sw/v1/GROUP/adapter/{name}/heartbeat`
- **鉴权模式（`IOT_AUTH_MODE`）**：`enforce`（默认，必须携带有效 `auth` HMAC-SHA256 签名，允许时间窗口 `±5 min`，同设备 `nonce` 防重放）；`compat`（仅放行无 `auth` 的历史报文，错签名/过期/错归属仍拒绝）。

**MQTT 遥测载荷样例**（支持 `props` 与 `points` 混用及 `ts` 为 RFC3339 或正整数 Unix 毫秒）：

```json
{
  "ts": "2026-12-20T08:00:00+08:00",
  "seq": 42,
  "backfill": false,
  "points": [
    { "code": "level", "value": 2.31, "flag": "M" },
    { "code": "ph", "value": null, "flag": "F" },
    { "code": "flow", "value": 12.5 }
  ],
  "flags": { "maint": false, "fault": false }
}
```

**HTTP 批量上报载荷样例（`HttpIngestBatch`）**：

```json
{
  "source": "edge-http",
  "items": [
    {
      "plantCode": "P01",
      "productKey": "pump",
      "deviceCode": "D1",
      "ts": 1766188800000,
      "props": { "flow": 3.5 }
    }
  ]
}
```

**适配器心跳载荷样例**：

```json
{
  "ts": 1766188800000,
  "protocol": "hj212",
  "plant_id": 1,
  "point_count": 12,
  "sample_sec": 60,
  "status": "online"
}
```

## 四、环境变量说明

### Rust 服务端环境变量（`iot-platform` 容器）

| 变量名 | 默认值（Compose） | 说明 |
| --- | --- | --- |
| `IOT_HTTP_ADDR` | `0.0.0.0:8090` | HTTP 服务监听地址（内部 API、`/healthz`、`/metrics`）。 |
| `IOT_HJ212_ADDR` | `0.0.0.0:2120` | HJ 212-2017 TCP 监听地址。 |
| `IOT_SL651_ADDR` | `0.0.0.0:6510` | SL 651-2014 TCP 监听地址。 |
| `IOT_MYSQL_URL` | `mysql://<user>:<pass>@mysql:3306/sw_platform` | 标准 `sqlx` MySQL 连接串。 |
| `IOT_REDIS_URL` | `redis://redis:6379/0` | Redis 连接串；若开启 `SW_REDIS_PASSWORD` 需使用 `redis://:<password>@redis:6379/0`。 |
| `IOT_MQTT_URL` | `mqtt://emqx:1883` | EMQX MQTT Broker 地址。 |
| `IOT_MQTT_USER` | 空（从 `.env` 注入） | MQTT 接入用户名。 |
| `IOT_MQTT_PASSWORD` | 空（从 `.env` 注入） | MQTT 接入密码（切勿硬编码或提交至仓库）。 |
| `IOT_INTERNAL_TOKEN` | 空（从 `.env` 注入） | `/internal/v1/*` 内部鉴权令牌，须与 Go 侧 `SW_IOT_INTERNAL_TOKEN` 一致。 |
| `IOT_AUTH_MODE` | `enforce` | 遥测签名鉴权模式：`enforce`（强校验）或 `compat`（兼容无签名历史包）。 |
| `TZ` | `Asia/Shanghai` | 容器时区。 |

### Go 主平台联调与 Compose 端口变量（`.env`）

| 变量名 | 示例/默认值 | 说明 |
| --- | --- | --- |
| `SW_IOT_PLATFORM_URL` | 留空（联调填 `http://iot-platform:8090`） | Go 主平台对接 Rust 物联网平台的地址；留空走内置 Go 物联网模式。 |
| `SW_IOT_INTERNAL_TOKEN` | 留空（部署用 `openssl rand -hex 32` 生成） | Go 与 Rust 共享的内部接口令牌。 |
| `IOT_HTTP_PORT` | `8090` | 宿主机回环映射端口（仅绑定 `127.0.0.1`）。 |
| `IOT_HJ212_PORT` | `2120` | 宿主机 HJ 212 回环映射端口（仅绑定 `127.0.0.1`）。 |
| `IOT_SL651_PORT` | `6510` | 宿主机 SL 651 回环映射端口（仅绑定 `127.0.0.1`）。 |

## 五、本地开发与 Docker 联调

### 本地测试与编译

在 `03-代码/sw-platform/iot-platform` 目录下执行：

```bash
# 运行工作区全部单元测试（核心模型、HMAC 鉴权、质量判定、四协议帧编解码）
cargo test

# 编译 Release 版本服务端二进制（当 workspace 包含 crates/server 后执行）
cargo build --release --bin sw-iot-server
```

### Docker Compose 启用 `iot` profile 联调

在 `03-代码/sw-platform` 目录下执行：

```bash
# 1. 初始化本地 .env（填入数据库、JWT、EMQX/MQTT 凭据及 SW_IOT_INTERNAL_TOKEN，切勿提交 .env）
cp deploy/.env.example .env

# 2. 联调 Rust 物联网平台时，在 .env 中设置：
#    SW_IOT_PLATFORM_URL=http://iot-platform:8090

# 3. 校验默认与 iot profile 配置语法（不启动容器）
docker compose config --quiet
docker compose --profile iot config --quiet

# 4. 启动含 emqx / iot-platform / iot-sim 的完整物联网链路
docker compose --profile iot up -d --build

# 5. 检查健康状态与 Go 主平台联调状态
curl -fsS http://127.0.0.1:${IOT_HTTP_PORT:-8090}/healthz
curl -fsS http://127.0.0.1:${IOT_HTTP_PORT:-8090}/metrics | head -n 40
```

如需构建时指定自定义 Cargo 镜像源，可向 `docker build` 传递 `--build-arg CARGO_REGISTRY=<索引地址>`。

## 六、健康检查与 Prometheus `/metrics` 指标说明

- **存活探针**：`GET /healthz`（返回 HTTP `200` 表示服务正常，Dockerfile 内置 `HEALTHCHECK` 每 `10s` 探测一次）。
- **指标抓取**：`GET /metrics`（标准 Prometheus 文本格式，仅建议在内网或通过回环端口抓取）。

重点观测指标类别：

| 指标类别 | 建议采集维度 / 标签 | 说明 |
| --- | --- | --- |
| 协议接入帧计数与错误率 | `protocol`（`mqtt` / `http` / `hj212` / `sl651` / `modbus_tcp` / `modbus_rtu`） | 监测各协议上行总帧数、CRC 校验失败、长度/格式错误及异常丢弃量。 |
| 设备鉴权与防重放拒绝数 | `reason`（与 `AuthError::reason()` 对齐：`auth_missing`、`auth_expired`、`signature_invalid`、`auth_replay`、`device_unknown` 等） | 监测异常接入、时钟偏移及重放攻击态势。 |
| 采样质量判定分布 | `quality`（`0` 正常 / `1` 缺测 / `2` 超量程 / `3` 恒值 / `4` 突变 / `5` 维护 / `6` 故障） | 监测现场仪表数据质量与故障比例。 |
| 内部接口与批量落库耗时 | 请求路径、状态码、批处理结果 | 监测 `/internal/v1/*` 调用延迟、MySQL 批量刷盘耗时与积压队列长度。 |
| 在线连接与通道状态 | 协议通道（TCP / MQTT） | 监测 HJ 212 / SL 651 长连接数、EMQX 订阅连接健康状态及设备影子更新吞吐。 |
