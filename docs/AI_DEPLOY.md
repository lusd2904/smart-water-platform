# AI 代理自主部署操作手册（AI Agent Deploy SOP）

> **本文档受众**：Claude Code、Codex、Cursor、Antigravity、Windsurf 等 AI 编程代理（同样适用于运维工程师）。  
> **设计目标**：让任意 AI 拿到本仓库后，无需人工反复问答，能够独立完成 **环境探测 → 安全配置生成 → 容器构建启动 → 首次造数等待 → 端到端健康与账号验收 → 常见故障自愈** 的全自动闭环。

---

## 0. 部署模式总览与选择策略

| 模式 | 适用场景 | 启动容器 | 前置要求 |
| :--- | :--- | :--- | :--- |
| **模式 A：标准 Docker 一键部署（默认推荐）** | 快速体验、全量演示、单机交付 | `mysql` + `backend` + `web` | Docker 24+、Compose v2、>= 4 GB 内存、>= 6 GB 磁盘 |
| **模式 B：对接已有外部/云上 MySQL 8.0** | 已有独立 MySQL / RDS 实例 | `backend` + `web` | 外部 MySQL 8.0+（`utf8mb4`）且允许本机访问 |
| **模式 C：完整物联网 MQTT 链路（`--profile iot`）** | 需要实时 EMQX + 模拟器 HMAC 遥测入库 | `mysql` + `emqx` + `backend` + `iot-sim` + `web` | 同模式 A，且必须为 EMQX/后端/模拟器生成独立 MQTT 账号口令 |
| **模式 D：本地源码开发 / 轻量 SQLite 单测** | 无 Docker 或本地二次开发 | 宿主机 Go 1.26 + Node 20 | Go 1.26+（国内设 `GOPROXY=https://goproxy.cn,direct`）、Node 20+ |

> **AI 决策规则**：除非用户明确指定模式 B/C/D，否则默认执行 **模式 A**。

---

## 1. 第一步：前置环境与端口探测（只读）

AI 在动手修改任何文件前，先执行一次只读探测：

```bash
# 1.1 检查 Docker / Compose 是否就绪
docker --version && docker compose version && docker info >/dev/null

# 1.2 检查默认端口（WEB_PORT=8088, MYSQL_PORT=13306）是否被占用
(lsof -iTCP:8088 -sTCP:LISTEN || ss -tlnp 2>/dev/null | grep ':8088' || echo "PORT_8088_FREE")
(lsof -iTCP:13306 -sTCP:LISTEN || ss -tlnp 2>/dev/null | grep ':13306' || echo "PORT_13306_FREE")

# 1.3 检查是否已存在 .env（若已存在且配置完整，不要盲目覆盖用户已有密码）
ls -la .env 2>/dev/null || echo "NO_DOT_ENV"
```

**端口冲突自愈规则**：
- 若 `8088` 被占用，在 `.env` 中顺延设置 `WEB_PORT=18088`（或下一个空闲端口），并在最终汇报中明确告知新端口；
- 若 `13306` 被占用，在 `.env` 中顺延设置 `MYSQL_PORT=23306`（仅影响宿主机映射，容器内 `SW_DB_PORT` 仍保持 `3306`）。

---

## 2. 第二步：生成安全 `.env` 配置文件

**严禁将 `.env` 或任何真实口令/密钥提交到 Git**（`.gitignore` 已忽略 `.env`）。  
后端强制要求 `SW_JWT_SECRET` 非空，否则启动直接报错退出（`config.ValidateSecurity()`）。

### 2.1 模式 A（标准一键部署）自动生成命令

若根目录尚无 `.env`，运行以下幂等脚本从 `deploy/.env.example` 生成并填入强随机口令：

```bash
cp deploy/.env.example .env

MYSQL_PW=$(openssl rand -hex 16)
JWT_SEC=$(openssl rand -hex 32)

python3 - "$MYSQL_PW" "$JWT_SEC" <<'PY'
import sys, pathlib
mysql_pw, jwt_sec = sys.argv[1], sys.argv[2]
p = pathlib.Path(".env")
lines = []
for line in p.read_text(encoding="utf-8").splitlines():
    if line.startswith("MYSQL_ROOT_PASSWORD="):
        lines.append(f"MYSQL_ROOT_PASSWORD={mysql_pw}")
    elif line.startswith("SW_DB_HOST="):
        lines.append("SW_DB_HOST=mysql")
    elif line.startswith("SW_DB_PORT="):
        lines.append("SW_DB_PORT=3306")
    elif line.startswith("SW_DB_NAME="):
        lines.append("SW_DB_NAME=sw_platform")
    elif line.startswith("SW_DB_USER="):
        lines.append("SW_DB_USER=root")
    elif line.startswith("SW_DB_PASSWORD="):
        lines.append(f"SW_DB_PASSWORD={mysql_pw}")
    elif line.startswith("SW_JWT_SECRET="):
        lines.append(f"SW_JWT_SECRET={jwt_sec}")
    else:
        lines.append(line)
p.write_text("\n".join(lines) + "\n", encoding="utf-8")
PY
chmod 600 .env
```

> **AI 校验点**：确保 `MYSQL_ROOT_PASSWORD` 与 `SW_DB_PASSWORD` 在连接内置 `mysql` 容器时**完全一致**，且 `SW_DB_HOST=mysql`、`SW_DB_PORT=3306`、`SW_DB_NAME=sw_platform`、`SW_DB_USER=root`。  
> **安全红线**：不要在终端日志或对话回复中打印 `.env` 中的具体密码或 `SW_JWT_SECRET` 明文。

### 2.2 关键环境变量完整契约

| 变量名 | 默认值（模式 A） | 必填 | 说明 |
| :--- | :--- | :---: | :--- |
| `MYSQL_ROOT_PASSWORD` | 随机 32 字符 hex | 是（模式 A/C） | 内置 MySQL 8.0 root 口令 |
| `SW_DB_HOST` | `mysql` | 是 | 数据库主机名（内置容器填 `mysql`，云库填实际 IP/域名） |
| `SW_DB_PORT` | `3306` | 是 | 数据库服务端口（容器网络内固定 `3306`） |
| `SW_DB_NAME` | `sw_platform` | 是 | 数据库名（字符集须 `utf8mb4`） |
| `SW_DB_USER` | `root` | 是 | 数据库用户名 |
| `SW_DB_PASSWORD` | 与 `MYSQL_ROOT_PASSWORD` 一致 | 是 | 数据库密码 |
| `SW_JWT_SECRET` | 随机 64 字符 hex | **强制必填** | JWT 签名密钥，留空后端直接拒绝启动 |
| `SW_SEED_DEMO` | `true` | 否 | `true` 时首次空库自动灌入演示数据并启动保活引擎；**真实生产环境必须设为 `false`** |
| `WEB_PORT` | `8088` | 否 | 宿主机暴露的前端/统一入口 HTTP 端口 |
| `MYSQL_PORT` | `13306` | 否 | 宿主机暴露的 MySQL 调试端口（仅绑定 `127.0.0.1`） |
| `SW_LLM_BASE_URL` / `SW_LLM_API_KEY` / `SW_LLM_MODEL` | 留空 | 否 | OpenAI 兼容水务大模型接口；留空时智能问数与研判自动走内置规则引擎，不影响部署 |
| `SW_IOT_ENABLE` | `false` | 否 | 仅模式 C 设为 `true`；为 `true` 时必须设置不同的 `SW_IOT_MQTT_USER` 与 `SW_IOT_SIM_USER` 及各自非空口令（禁止含 `,` 或 `"`） |

---

## 3. 第三步：构建并启动服务

### 3.1 模式 A（标准全栈演示）

```bash
docker compose up -d --build
```

> **构建加速说明**：
> - `backend/Dockerfile` 已内置 `GOPROXY=https://goproxy.cn,direct`（基于 `golang:1.26-alpine` 多阶段构建）；
> - `frontend/Dockerfile` 已内置 `npm config set registry https://registry.npmmirror.com`（基于 `node:20-alpine` + `nginx:1.27-alpine`）。
> - 若部署机器在海外且 `npmmirror` / `goproxy.cn` 较慢，可临时改为官方源 `https://proxy.golang.org,direct` 与 `https://registry.npmjs.org`。

### 3.2 模式 B（外接云上 MySQL，不启内置 mysql 容器）

先在 `.env` 中填入云库的 `SW_DB_HOST`、`SW_DB_PORT`、`SW_DB_NAME`、`SW_DB_USER`、`SW_DB_PASSWORD`（若是真实生产库同时设置 `SW_SEED_DEMO=false`），再执行：

```bash
docker compose up -d --build --no-deps backend web
```

### 3.3 模式 C（启用 EMQX + 模拟器实时物联网链路）

在 `.env` 中额外设置：
- `SW_IOT_ENABLE=true`
- `EMQX_DASHBOARD_USER=admin` 及强随机 `EMQX_DASHBOARD_PASSWORD`
- 两个**互不相同**、仅含 `[A-Za-z0-9_.-]` 的用户名 `SW_IOT_MQTT_USER=sw_backend`、`SW_IOT_SIM_USER=sw_iotsim`，以及各自强随机口令（不可含 `,` 或 `"`）

然后启动：

```bash
docker compose --profile iot up -d --build
```

---

## 4. 第四步：等待初始化完成与端到端验收

首次启动时，`backend` 会自动建表（GORM `AutoMigrate`），若 `SW_SEED_DEMO=true` 且库内无组织数据，将自动执行约 **120 万条全流域演示数据初始化 + 五大领域校准引擎**，耗时约 **60 ~ 180 秒**（取决于机器磁盘 IOPS）。此期间 `backend` 尚未开始监听 `:8080`，属于正常现象，**切勿误判为卡死并反复重启容器**！

### 4.1 轮询等待全部容器 `healthy`

```bash
# 查看容器健康状态（等待 mysql、backend、web 全部 healthy）
docker compose ps

# 如需观察首次造数进度
docker compose logs --tail=50 backend
```

当日志出现 `sw-platform listening on :8080 (db=mysql)` 且 `docker compose ps` 中三容器均为 `healthy` 时，进入验收。

### 4.2 端到端 API 自动验收脚本

AI 必须运行以下验证确认前后端打通（将 `8088` 替换为实际 `WEB_PORT`）：

```bash
WEB_PORT=$(grep '^WEB_PORT=' .env | cut -d= -f2)
WEB_PORT=${WEB_PORT:-8088}
BASE="http://127.0.0.1:${WEB_PORT}"

# 1. 前端首页返回 200
curl -fsSI "${BASE}/" | head -n 1

# 2. 后端健康检查返回 code=0
curl -fsS "${BASE}/api/healthz" && echo

# 3. 演示账号登录并拉取集团综合驾驶舱与供水总览（仅 SW_SEED_DEMO=true 时执行）
TOKEN=$(curl -fsS -X POST "${BASE}/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"Sw@2026"}' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['token'])")

curl -fsS -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/cockpit/overview" | head -c 300 && echo
curl -fsS -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/supply/overview" | head -c 300 && echo
```

全部命令退出码为 `0` 且 JSON 返回 `code: 0`，即判定部署验收通过！

也可直接运行仓库自带的一键全链路自检脚本，自动核验 `.env` 关键配置、Docker 容器与 10+ 核心板块接口：

```bash
bash scripts/doctor.sh
```

> 本仓库已在 `.github/workflows/ci.yml` 配置全栈 CI 门禁（Go 1.26 `vet/test/build` + Node 20 `check/build/check:dist` + 全部独立模块校验脚本）。

---

## 5. 本地源码开发与全量质检命令（模式 D）

如果用户要求修改代码后再部署，AI 修改完代码必须跑通以下双端质检链：

### 5.1 后端（Go 1.26）

```bash
cd backend
GOPROXY=https://goproxy.cn,direct go vet ./...
GOPROXY=https://goproxy.cn,direct go test ./...
GOPROXY=https://goproxy.cn,direct go build ./...
```

也可直接用 SQLite 快速本地启动（无需 MySQL）：

```bash
cd backend
SW_DB_DRIVER=sqlite SW_DSN=sw_demo.db SW_JWT_SECRET="$(openssl rand -hex 32)" SW_SEED_DEMO=true go run ./cmd/server
```

### 5.2 前端（Node 20+）

```bash
cd frontend
npm ci
npm run check          # 全量 51+ 项静态业务/HUD/3D/安全契约检查
npm run build          # Vite 生产构建
npm run check:dist     # 校验产物包结构，强制要求 ECHARTS_IN_INDEX=0（ECharts 严禁进入首屏入口包）
```

> 宿主机没有 Go 1.26 或 Node 20 时，推荐直接使用容器执行质检：  
> - `docker run --rm -v "$PWD/backend:/src" -w /src -e GOPROXY=https://goproxy.cn,direct golang:1.26-alpine go test ./...`  
> - `docker run --rm -v "$PWD/frontend:/app" -w /app node:20-alpine sh -c "npm ci && npm run check && npm run build && npm run check:dist"`

---

## 6. 常见故障自愈矩阵

| 现象 / 报错关键字 | 根因 | AI 自愈动作 |
| :--- | :--- | :--- |
| `未配置环境变量 SW_JWT_SECRET，拒绝启动` | `.env` 中 `SW_JWT_SECRET` 为空或未创建 `.env` | 生成 64 位 hex 写入 `.env` 后重启 `backend` |
| `Access denied for user 'root'@'...'` | `.env` 里的 `SW_DB_PASSWORD` 与 `MYSQL_ROOT_PASSWORD` 不一致，或历史 `mysql-data` 卷保留了旧密码 | 核对两项密码一致；若为全新部署且允许清库，执行 `docker compose down -v && docker compose up -d --build` |
| `backend` 长时间 `starting` 超过 2 分钟 | 首次启动正在灌入 120 万条演示数据（正常） | 检查 `docker compose logs --tail=30 backend` 与 `docker stats`，无报错则继续等待至监听 `:8080` |
| `port is already allocated` | 宿主机 `8088` 或 `13306` 端口冲突 | 修改 `.env` 中 `WEB_PORT` 或 `MYSQL_PORT` 为空闲端口后重新 `docker compose up -d` |
| `Data too long for column` / `too many placeholders` | 非 MySQL 8.0 旧库或自定义改表脚本未同步 | 确保使用 MySQL 8.0+ 与当前仓库最新 `master`，勿手动降级表结构 |
| `EMQX requires non-empty backend and simulator MQTT credentials` | 启用了 `--profile iot` 但 `.env` 未配齐两组不同 MQTT 账号口令 | 补充 `SW_IOT_MQTT_USER/PASSWORD` 和 `SW_IOT_SIM_USER/PASSWORD`（用户名不同且无 `,` `"`） |
| 地图底图瓦片空白 | 离线内网无法直连默认高德瓦片源 | 在 `docker-compose.yml` 为 `backend` 配置 `SW_TILE_URL` 指向内网瓦片服务，或保留深蓝工程网格模式（3D 与 SVG 业务图层不受影响） |
| 页面显示“演示/未接入”而非真实业务数据 | 处于演示模式或尚未写入实时 MQTT 测点 | 属平台防造假设计契约，详见 [docs/DATA_GENERATION_STANDARD.md](DATA_GENERATION_STANDARD.md) |

---

## 7. 切入真实生产环境安全检查清单

当您准备将本项目用于真实水务集团/试点项目而非演示时，**必须逐项完成以下切换**：

1. **彻底关闭演示造数**：在 `.env` 中设置 `SW_SEED_DEMO=false`、`SW_DEMO_FEED=false`，使用空生产库启动（系统仅自动建表，绝不写入演示资产或虚构读数）；
2. **高强度凭据与隔离**：更换高强度 `SW_JWT_SECRET`、`MYSQL_ROOT_PASSWORD`、`SW_DB_PASSWORD`，配置 `SW_ENV=prod` 与精确的 `SW_CORS_ORIGINS`（禁止生产留 `*`）；
3. **关闭或替换默认演示账号**：若曾从演示库迁移，务必立即删除或重置 `admin` / `jituan` / `quyu` / `jinhu` 默认密码；
4. **开启 HTTPS 反向代理**：在 `web` 容器前接入 TLS 终结（Nginx / Caddy / 云负载均衡），配置 `SW_TRUSTED_PROXIES` 仅信任实际代理网段；
5. **开启 MQTT 严格签名校验**：接入现场网关时保持 `SW_IOT_AUTH_MODE=enforce`（设备级 HMAC-SHA256 + 防重放 Nonce）。
