# 劳纪通 · 校园公益劳动数智协同平台

面向高校公益劳动教育的双端协同平台，由 **Go 后端**、**Web 管理端（Vue 3 + Element Plus）** 与 **学生端（uni-app，支持微信小程序与 H5）** 组成，共用同一套 API 与数据库。

围绕同一条劳动记录，完整覆盖：**活动发布与定向报名 → 现场动态码/二维码与定位考勤 → 带队管理与完成存证 → 缺卡/异常补签核实 → 学院认定与更正复核 → 学时明细、多维个人报告与统计导出**。

> **说明**：演示环境中的人物、活动、学分规则（标记为 `DEMO-1`）均为虚构演示数据，不代表任何学校的正式规定或真实成绩。

---

## 界面预览

### 学生端（微信小程序 / H5）

| 活动广场 | 活动详情 | 幼苗计时 |
| :---: | :---: | :---: |
| <img src="docs/screenshots/current/mini-home.png" alt="活动广场" width="240" /> | <img src="docs/screenshots/current/mini-detail.png" alt="活动详情" width="240" /> | <img src="docs/screenshots/current/mini-clock.png" alt="幼苗计时" width="240" /> |

| 我的 | 个人报告 · 画像 | 个人报告 · 图表 |
| :---: | :---: | :---: |
| <img src="docs/screenshots/current/mini-mine.png" alt="我的" width="240" /> | <img src="docs/screenshots/current/mini-report.png" alt="个人报告 · 画像" width="240" /> | <img src="docs/screenshots/current/mini-report-charts.png" alt="个人报告 · 图表" width="240" /> |

### Web 管理端

| 总览工作台 | 活动管理 |
| :---: | :---: |
| <img src="docs/screenshots/current/web-dashboard.png" alt="总览工作台" width="420" /> | <img src="docs/screenshots/current/web-activities.png" alt="活动管理" width="420" /> |

---

## 核心功能

### 学生端（微信小程序 / H5）
- **活动广场**：支持「当前活动 / 历史活动 / 正在报名 / 即将开放 / 已报名 / 待审核 / 名额已满 / 报名截止」状态筛选与多维度排序，支持日期与紫霄校区片区过滤。
- **活动详情**：全景封面展示发布人、报名时间、活动时间、名额进度、签到范围与任务说明；活动已结束但处于签退宽限窗口时保留签退入口。
- **现场签到 / 签退**：
  - 严格分离 **6 位现场码** 与 **15 秒动态二维码**（`ljt|qr|2|...`），互不通用。
  - 签到/签退均校验 WGS84 地理围栏、定位精度、设备标识与瞬移检测，客户端采用密封核验凭证提交。
  - 签到成功后直达**幼苗成长计时页**，签退成功弹出居中回执弹窗。
- **个人中心与记录**：提供参加历史、学时明细（精确到两位小数与跨学期筛选）、补签/更正申请，以及实名自拍头像与微信静默登录。
- **个人报告（多维可视化）**：
  - 目标达成圆环、完成场次、带队场次与双卡完成率概览。
  - **五维 SVG 雷达图**：时长达成、参与频次、双卡守约、片区广度、带队服务。
  - **2×2 圆弧排名仪表盘**：班级、专业、学院、全校真实名次与领先比例。
  - **自适应趋势图**：单月多场为面积折线图（可直达对应记录），多月为柱线叠加趋势图（支持按月切换）。
  - **片区分布环形图（Donut）**、角色占比与成长里程碑，支持一键复制报告摘要与切换学期。

### 带队学生现场管理
- 在学生端「我的 → 我的活动」管理本人带队的场次，支持报名审核、动态发码/展示二维码、拍摄带服务端授时与溯源码水印的完成照片、切换签退及查看名单。
- 活动结束后，带队人按实际开场至结束（最晚至计划结束）自动计入带队时长，不占报名名额。

### Web 管理端
- **全校管理员 / 学院管理员 / 审核账号**分权协作，支持定向发布（按学院/年级/班级）、名单批量导入、跨院指派带队人、现场投屏大屏、高德地图选点与多围栏配置。
- **认定审核与更正复核**：正常记录批量认定（混入异常或版本冲突整批拒绝）；更正前预览时长、学分与记录状态前后变化，已授分记录变更自动进入待复核流程。
- **统计与导出**：按班级、学生、活动汇总，支持导出 UTF-8 BOM CSV 报表（含批次与防公式注入转义）。

---

## 技术栈

| 层级 | 技术选型 |
|---|---|
| 后端 | Go 1.27、Gin、pgx（PostgreSQL 17）、go-redis（Redis 8） |
| Web 管理端 | Vue 3.5、Vite 6、Element Plus、dayjs、lucide-vue-next、qrcode、高德地图 JS API 2.0 |
| 学生端 | uni-app（Vue 3.4）、uni-ui、dayjs、jsqr、qrcode-generator、tweetnacl |
| 自动化测试 | Go `testing`（单元 + 真实 PG/Redis 集成测试）、Playwright（端到端回归） |

---

## 目录结构

```text
.
├─ server/              # Go + Gin + PostgreSQL + Redis 后端服务与测试
├─ web/                 # Vue 3 + Vite + Element Plus 管理端
├─ mini/                # uni-app 学生端（微信小程序 & H5）
├─ contracts/api.md     # 前后端接口契约（字段、状态枚举与接口说明）
├─ qa/                  # Playwright 端到端验收与回归脚本
├─ deploy/              # 启动、停止、演示库重置与环境说明脚本
├─ docs/
│  ├─ IMAGE_SOURCES.md  # 演示图片与插画来源署名
│  └─ licenses/         # 前端第三方依赖许可原文
├─ 启动劳纪通.cmd        # Windows 一键启动演示环境
└─ README.md
```

---

## 快速开始（Windows 本地演示）

详细便携环境配置见 [deploy/ENVIRONMENT.md](deploy/ENVIRONMENT.md)。

```powershell
# 启动 PostgreSQL、Redis、Go API（:18080）、Web 管理端（:5186）与学生端 H5（:5187）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\start.ps1
# 或直接双击 启动劳纪通.cmd
```

常用运维命令：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\stop.ps1              # 停止应用进程
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\reset-demo.ps1 -Yes  # 重置演示库并写入种子数据
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\status.ps1   # 查看 DB / Redis 状态
```

### 演示账号（统一密码 `demo123`）

| 账号 | 角色 | 说明 |
|---|---|---|
| `admin` | 全校管理员 | 活动发布、跨院带队指派、核实认定、统计导出 |
| `stu1` | 学生 | 222 分钟，可体验首页筛选、活动详情与现场签到 |
| `stu2` | 学生 | 375 分钟，含完整记录与缺签退样本，适合体验个人报告与补签流程 |
| 扩展账号 | — | `host2`、`s01–s06`、`c01–c30`、`d01–d05`（均为演示数据） |

---

## 构建与部署

```powershell
# 1. Web 管理端 -> web/dist
Push-Location web; npm run build; Pop-Location

# 2. 学生端 H5 -> mini/dist/build/h5（挂载到子路径时指定 VITE_H5_BASE）
Push-Location mini; $env:VITE_H5_BASE='/h5/'; npm run build:h5; Pop-Location

# 3. 微信小程序 -> mini/dist/build/mp-weixin（用微信开发者工具导入）
Push-Location mini; $env:VITE_API_ORIGIN='https://your-domain.example'; npm run build; Pop-Location

# 4. Go 后端
Push-Location server; go build -o bin/laoji-api ./cmd/api; Pop-Location
```

### 主要环境变量

| 变量 | 说明 |
|---|---|
| `LJT_ADDR` | API 监听地址（默认 `127.0.0.1:18080`） |
| `LJT_DATABASE_URL` | PostgreSQL 连接串 |
| `LJT_REDIS_ADDR` | Redis 地址 |
| `LJT_WX_APP_ID` / `LJT_WX_APP_SECRET` | 微信小程序 AppID 与 Secret（仅服务端使用） |
| `LJT_CODE_TTL_SECONDS` / `LJT_QR_TTL_SECONDS` | 6 位现场码 / 动态二维码轮换周期（默认 60s / 15s） |
| `LJT_AMAP_JS_KEY` / `LJT_AMAP_WEB_KEY` / `LJT_AMAP_SECURITY_CODE` | 可选高德地图配置（缺失时自动降级为预设坐标与手动经纬度） |

> 所有 `.env`、密钥文件与本机部署脚本均已加入 `.gitignore`，请勿提交至代码仓库。

---

## 测试

```powershell
# 后端单元测试与集成测试
cd server
go vet ./...
go test ./internal/app -count=1

# 前端独立验收脚本（需先通过 qa/start.ps1 启动独立 QA 实例）
node qa/activity-menu.mjs
node qa/clock.mjs
node qa/scan-proof.mjs
```

---

## 素材与许可

- 活动封面照片为 Wikimedia Commons 公开许可占位图，非实景照片，来源与署名见 [docs/IMAGE_SOURCES.md](docs/IMAGE_SOURCES.md)。
- 第三方前端依赖许可原文位于 [docs/licenses/](docs/licenses/)。

## 已知限制

- 定位与设备校验仅作辅助到场证据，不替代人工核实与抽查；客户端软设备标识在清缓存或换机后会变化。
- 尚未接入学校统一身份认证、教务系统及人脸比对服务。
- 演示环境当前以单学期与 `DEMO-1`（480 分钟 → 0.50 学分）规则运行。
