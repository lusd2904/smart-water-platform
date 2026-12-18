# 智慧水务 AI 综合管控与数字孪生平台（Smart Water Platform）

> **开源只读声明**：本仓库为**公开只读（Read-Only Public）**项目，支持任意学习、演示、Fork 并在您自己的环境中自主部署或二次开发；**主仓库不接受外部代码推送与 Pull Request**（详见 [CONTRIBUTING.md](CONTRIBUTING.md)）。

覆盖 **供水全链 · 排水防汛 · 污水厂 3D 孪生 · 水利水雨情 · 农村供排污 · AI 智能中枢 · 业务系统闭环** 的全栈智慧水务数字孪生平台。内置行业国标级数据生成与保活引擎，**支持直接交给 AI 编程代理一键自主部署与跨城市数据定制**。

---

## 一、让 AI 帮你一键自主部署（推荐）

拿到本仓库后，您无需手动排查环境或逐条敲命令。直接把以下提示词复制给任意 AI 编程助手（如 **Claude Code / Codex / Cursor / Antigravity / Windsurf**）：

```text
请先完整阅读本仓库的 docs/AI_DEPLOY.md，严格按照其中的自动化部署 SOP 为我完成本项目部署：
1. 探测本机 Docker / Docker Compose 与端口（默认 Web 8088、MySQL 13306）可用性，若端口冲突请自动顺延可用端口；
2. 基于 deploy/.env.example 在项目根目录生成 .env，使用安全随机值填写 MYSQL_ROOT_PASSWORD、SW_DB_PASSWORD（两者保持一致）和 64 位十六进制 SW_JWT_SECRET，切勿将 .env 提交到 Git；
3. 执行 docker compose up -d --build 启动 mysql、backend、web 三容器，等待全部进入 healthy 状态（首次启动自动建表并初始化约 120 万条演示数据，通常需 1~2 分钟）；
4. 调用 /api/healthz 与演示账号登录接口完成端到端验收；
5. 完成后向我汇报最终访问地址、默认演示账号与关键健康状态。
```

> 若希望替换为**您所在城市/水务集团的真实口径或定制造数**，请继续对 AI 说：
> ```text
> 请阅读 docs/DATA_GENERATION_STANDARD.md，按照规范中的物理守恒公式、国标口径和「跨城市迁移 SOP」，将演示数据定制为【XX 市水务集团】的组织架构、坐标边界与厂站参数，并跑通全部后端单测和前端构建校验。
> ```

---

## 二、手动 3 步快速启动

前置条件：已安装 Docker 24+ 与 Docker Compose v2，可用内存建议 >= 4 GB。

```bash
# 1. 复制环境变量模板
cp deploy/.env.example .env

# 2. 写入必填安全口令（MySQL 密码与 JWT 签名密钥）
MYSQL_PW=$(openssl rand -hex 16)
JWT_SEC=$(openssl rand -hex 32)
sed -i.bak \
  -e "s/^MYSQL_ROOT_PASSWORD=.*/MYSQL_ROOT_PASSWORD=${MYSQL_PW}/" \
  -e "s/^SW_DB_PASSWORD=.*/SW_DB_PASSWORD=${MYSQL_PW}/" \
  -e "s/^SW_JWT_SECRET=.*/SW_JWT_SECRET=${JWT_SEC}/" \
  .env && rm -f .env.bak

# 3. 构建并后台启动（mysql + backend + web）
docker compose up -d --build
```

等待容器健康（`docker compose ps` 全部显示 `healthy`）后，浏览器打开：

- **访问地址**：`http://127.0.0.1:8088`（或您在 `.env` 中自定义的 `WEB_PORT`）
- **健康检查**：`http://127.0.0.1:8088/api/healthz`（返回 `{"code":0,"data":{"status":"ok"}}`）
- **一键诊断**：`bash scripts/doctor.sh`（一键核验 `.env`、容器健康、登录鉴权与全流域 API 连通性）
- **全站快捷操作**：驾驶舱支持 `⌘K / Alt+K` 全域指挥快搜与一键水务运营简报导出，支持 `ErrorBoundary` 模块异常隔离与 3D WebGL 上下文自愈。

### 默认演示账号（仅 `SW_SEED_DEMO=true` 时初始化）

| 账号 | 密码 | 角色 | 数据权限范围 |
| :--- | :--- | :--- | :--- |
| `admin` | `Sw@2026` | 系统管理员 | 全集团 + 系统管理/IoT 凭据 |
| `jituan` | `Sw@2026` | 集团调度中心 | 全集团业务视角（3 大区域 / 8 座厂站） |
| `quyu` | `Sw@2026` | 区域经理 | 园区-吴中区域（含下属厂站） |
| `jinhu` | `Sw@2026` | 厂长 | 金湖水质净化厂（单厂级隔离） |
| `banzu` | `Sw@2026` | 运行班组 | 金湖水质净化厂（班组巡检/值班实操视角） |

> **生产安全提示**：切入真实生产库时，请务必在 `.env` 中设置 `SW_SEED_DEMO=false`，停用演示种子与保活协程，并更换所有账号密码及 `SW_JWT_SECRET`。

---

## 三、核心业务板块与技术栈

### 业务能力全景

| 板块 | 核心功能与行业标准 |
| :--- | :--- |
| **整合驾驶舱** | 集团综合驾驶舱、区域水量平衡、城市 3D 沙盘、四工艺对标考核、经营损益、基建甘特、双重预防安全监管 |
| **供水全链** | 供水总览、水源地与净水厂 3D 孪生、五级 DMA 管网漏损（CJJ 92-2016 水平衡 / MNF / ILI）、二次供水泵房（CJJ 140）、全流程水质保障（GB 5749-2022）、峰谷供水调度、农村供水 32 站 |
| **排水防汛与农污** | 排水 3D 孪生、排水户画像、管网拓扑与纵断面、排水泵站与调蓄池 3D、排口与河道断面（GB 3838）、防汛排涝内涝推演、厂站网河一体化调度、农村污水三率考核 |
| **污水厂 3D 孪生** | 「运行态势 / 工程模型」双视图、17 座工业级构筑物 3D 模型、**全站 3D 模型组成查询与立体爆炸拆解**、精确曝气与智能加药、水质合规、ISO 10816-3 设备运维、污泥能源闭环 |
| **水利防汛** | 水雨情三道防线、24h 实况+预报面雨量、水库大坝枢纽与安全断面 3D、复式堤防断面 3D、河道洪水演进 3D、闸泵生态联合调度 |
| **AI 中枢** | 模型与水务知识库、自然语言智能问数、智能报表、低代码页面生成、带证据链的智能体研判、四大水务场景视觉算法、72h+24h 预测优化、随身 AI 助手 |
| **业务系统与 IoT** | 预警处置与工单闭环、调度会签与规则引擎、设备全生命周期/大修决算/特检锁票/备件ABC、一户一档/管网GIS质检/数字化移交、专业LIMS化验/GB 30871八大作业票/培训消防围栏SOS、排污许可与执行报告/双碳排放与绿电MRV、水利四预后台、供水CIS营业/96xxx与爆管关阀闭环、工程转固与业财按效结算、外委扣款与农水考核、全域待办指挥中心、移动外勤H5（`/m`）、公众报装与进度查询（`/open`）、物联网多协议网关与数据血缘月报锁 |

### 技术栈

- **后端**：Go 1.26 + Gin + GORM + MySQL 8.0（本地开发/单测兼容 SQLite；可选 EMQX 5.8 MQTT 网关、TDengine 时序扩展）
- **前端**：React 18 + Vite 5 + Three.js 0.160（程序化 3D 工业模型 + 爆炸拆解引擎）+ MapLibre GL + ECharts 5（严格异步分包，`ECHARTS_IN_INDEX=0`）
- **部署**：Docker Compose 多阶段构建 + Nginx 1.27 反向代理与安全响应头

---

## 四、目录结构与核心文档

```text
.
├── backend/                     # Go 后端源码（cmd/server、internal/handler、internal/seed 等）
├── frontend/                    # React + Three.js + MapLibre 前端源码与静态质检脚本
├── deploy/                      # 部署模板（.env.example、nginx.conf、emqx/acl.conf、tdengine）
├── docs/
│   ├── AI_DEPLOY.md             # 面向 AI 代理的自主部署 SOP 与故障自愈手册
│   ├── DATA_GENERATION_STANDARD.md  # 智慧水务行业数据生成标准、物理守恒公式与迁移指南
│   ├── 开发计划.md               # 产品阶段规划与架构记录
│   └── 现场试点交付与收益验收模板.md  # 现场试点数据验收与收益口径模板
├── scripts/                     # 端到端冒烟、API 审计与 3D 视觉核验脚本
├── docker-compose.yml           # 一键编排（mysql / backend / web，及可选 iot / redis profile）
├── CONTRIBUTING.md              # 公开只读策略与二次开发说明
└── README.md
```

### 延伸阅读

- **[AI 自主部署手册（docs/AI_DEPLOY.md）](docs/AI_DEPLOY.md)**：给 AI 代理直接执行的端到端部署流程、端口/环境变量契约、可选 IoT/云库架构及常见故障自愈矩阵。
- **[水务行业数据生成标准（docs/DATA_GENERATION_STANDARD.md）](docs/DATA_GENERATION_STANDARD.md)**：六大业务板块的物理守恒公式、国标/行标阈值、数据库表契约、MQTT 鲜度红线以及换城市定制造数指南。
- **[公开只读说明（CONTRIBUTING.md）](CONTRIBUTING.md)**：仓库写权限管控与 Fork 自用说明。
