# 劳纪通——校园公益劳动数智协同平台

2026 年 12 月 24 日界面复核　[下一版 PRD](docs/PRD-20261224.md) · [下一步计划](docs/PLAN-20261224.md) · [实屏对照与测试边界](docs/UI-20261224.md)

莆田学院计算机与大数据学院 · 首届 AI+软件开发创新竞赛参赛作品（三人赛）。

网页（带队人 / 学院审核人）+ 微信小程序（学生）双端共用一套 Go 后端。围绕**同一条劳动记录**，把“报名 → 现场签到签退 → 劳动核实 → 认定审核 → 学分复核 → 统计导出”讲清楚：参加了多久、为什么这样算、漏记之后谁能改。所有人物、活动、规则与学分均为**虚构演示数据**，认定规则标记为 `DEMO-1`，不代表任何学校的正式规定或真实成绩。

| 学生端 · 活动广场 | 学生端 · 活动详情 | 学生端 · 劳动记录 |
|---|---|---|
| ![mini home](docs/screenshots/hig-20261224/feed-390.png) | ![mini detail](docs/screenshots/hig-20261224/polish-390-detail.png) | ![mini record](docs/screenshots/hig-20261224/polish-390-record.png) |

| 管理员 · 工作台 | 认定审核 · 预览变更 | 学期统计 |
|---|---|---|
| ![web dashboard](docs/screenshots/web-host-dashboard.png) | ![web preview](docs/screenshots/web-audit-preview.png) | ![web stats](docs/screenshots/web-audit-stats.png) |

更多截图：`docs/screenshots/`（学生端登录/首页/详情/我的/记录/个人信息/申请核对/输码/回执/现场管理（现场码与动态二维码）；网页端登录/活动/编辑/名单/投屏/核实/统计/预览/现场设置）。定位防作弊专项：`web-editor-geo.png`（编辑抽屉现场核验与范围·高德地图选点）、`web-projector-geo.png`（投屏定位提示）、`web-review-geo.png`（审核抽屉定位拦截明细）、`mini-geo-ok.png`/`mini-geo-blocked.png`（学生端成功回执与拦截面板）、`mini-geo-record.png`（记录页定位证据与拦截列表）。

视觉体系为“深薄荷绿 + 暖白”：主按钮 `#067458` 渐变（`#088060 → #067458 → #05694f`，白字、按压 `#076c53`），薄荷浅底 `#eef7f4` 承载标签与信息条，琥珀 `#a8500a` 仅用于倒计时/提醒，红仅用于危险动作；卡片、输入框（1.5px 边框 + 聚焦描边与 3px 焦点环）和分隔线使用加深边框提升对比度；系统字体栈（`SF Pro Text` / `PingFang SC` / `-apple-system`）配合宋体品牌字标。弹层统一为 `AppSheet`：短确认居中独立卡片，富内容/选项为底部工作单；底部导航居中快捷「签到/签退」入口；加载态为抽芽动画 `Sprout`。前一轮设计与文案审查见 [docs/UI-20261223.md](docs/UI-20261223.md)。

---

## 1. 目录结构

```
F:\ai软件
├─ README.md                 本文件：运行、测试、演示与交付说明
├─ PRD.md / PLAN.md          产品需求文档 / 实施与交付计划（调研阶段产出）
├─ RESEARCH.md / SCOPE.md    调研与选型依据 / 范围确认稿
├─ ACCEPTANCE.csv            39 条验收用例与实际执行状态（T01–T39；含定位防作弊 T31–T36、现场核验分离与发布者现场设置 T37–T38、文案与弹层规范 T39）
├─ contracts/api.md          前后端联调契约（字段、枚举、接口）
├─ docs/
│  ├─ VERIFICATION.md        验证环境、复跑命令、证据与未实测项
│  ├─ DEMO_SCRIPT.md         录屏 / 现场答辩演示脚本（对齐实际界面）
│  ├─ IMAGE_SOURCES.md       演示封面照片、插画、依赖许可与署名
│  ├─ licenses/              前端依赖许可原文
│  └─ screenshots/           最终验收截图
├─ research/                 DeepSeek 四条调研线原始产出与证据（竞赛过程材料）；增补“定位验证与防作弊调研”Geo-anticheat.md
├─ server/                   Go + Gin + PostgreSQL + Redis 后端（含 README、单测与集成测试）
├─ web/                      Vue 3 + Vite + Element Plus 网页端（带队人 / 学院审核人）
├─ mini/                     uni-app（Vue 3）微信小程序（学生端，可同时构建 mp-weixin 与 H5）
├─ qa/                       双端验收脚本（Playwright / automator / 并发 / 一致性）
├─ deploy/                   本机环境、启动/停止/重置与 Windows 便携工具脚本
├─ output/                   验收截图与测试日志（本地产物，不入库）
└─ 启动劳纪通.cmd            一键启动 DB + API + 网页端 + 学生端 H5（演示用）
```

## 2. 技术栈与精确版本（本机实测）

| 组件 | 版本 | 说明 |
|---|---|---|
| Go | `go1.27.5 windows/amd64` | `.tools/go` 便携工具链 |
| Gin / pgx / go-redis | 1.12.0 / 5.13.0 / 9.24.1 | 单 Gin 服务，直连 PostgreSQL 与 Redis |
| PostgreSQL | 17.12（x86_64-windows） | 本机 `127.0.0.1:55432` 库 `laoji` |
| Redis | 8.12.2（Windows 构建） | 本机 `127.0.0.1:56379` |
| Node.js | v24.14.1 | 前端构建与验收脚本 |
| 网页端 | Vue 3.5 / Vite 6.4.6 / Element Plus 2.14.10 / dayjs 1.11.23 / lucide-vue-next 0.468.0 / qrcode 1.5.4；高德 JS API 2.0（动态加载，底图 + 服务代理） | 生产构建 JS 分片合计约 693 KiB、CSS 约 202 KiB（组件按需引入） |
| 小程序 | @dcloudio/uni-app `3.0.0-5030920261208001` / Vue 3.4.21 / uni-ui 1.5.12 | `mp-weixin` 包约 1.4 MB；H5 包约 1.7 MB |
| 地图 | 高德开放平台 Web 端 JS API 2.0 + Web 服务 REST（由 Go 服务端 `/maps/*` 与 `/_AMapService` 代理） | 底图/POI/逆地理编码为 GCJ-02；入库与围栏为 WGS84，仅在前端展示/选点边界换算；JS API 安全密钥仅由服务端代理注入，密钥不入源码与交付包，缺失时自动降级 |
| 微信开发者工具 | Stable 2.01.2510290（基础库 3.17.4，游客模式） | 编译与运行期核对；**未做真机验证** |
| Playwright | 1.66.0（Chrome） | 双端自动化验收（网页 1440/1280，学生端 390×844） |

Windows 便携环境（`.tools/`）由 `deploy/windows/` 准备，完整说明见 [deploy/ENVIRONMENT.md](deploy/ENVIRONMENT.md)。`.tools/` 已整体忽略，不随仓库分发。

## 3. 启动（Windows，本机演示）

> 需要本机 `.tools/` 便携工具链已就位（Go / PostgreSQL / Redis / Node）。若在新机器上按本仓库复现，请先阅读 `deploy/ENVIRONMENT.md` 重新准备对应版本。

```powershell
# 在 F:\ai软件 下（无需管理员）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\start.ps1        # 或双击 启动劳纪通.cmd
```

脚本会：启动 PostgreSQL 与 Redis（如尚未运行）→ 构建并启动 API `http://127.0.0.1:18080`（空库自动建表并写入种子）→ 启动网页端 `http://127.0.0.1:5186/` 与学生端 H5 `http://127.0.0.1:5187/`。已有服务在监听时不会重复启动。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\stop.ps1              # 停止 start.ps1 启动的应用进程（DB/Redis 保留）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\reset-demo.ps1 -Yes  # 清空 laoji 并重写干净种子（录制/演示前用）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\status.ps1   # 只读查看 DB/Redis 状态
```

微信小程序：用微信开发者工具导入 `mini/dist/build/mp-weixin`（游客模式即可打开；开发时也可 `cd mini && npm run dev:mp-weixin`）。小程序请求地址默认 `http://127.0.0.1:18080`，可用环境变量 `VITE_API_ORIGIN` 覆盖；正式发布需在 `mini/src/manifest.json` 填入真实 AppID，并在微信公众平台配置合法 HTTPS 请求域名（当前为演示地址，真机需按此调整）。

**首页错位或点击失效时**，先看首页是否横向挤出屏幕。若列表错位或调试器报告找不到处理 `select` 的方法，在微信开发者工具右上角的清理菜单中只选「清除编译缓存」，再「编译」。无需清空模拟器数据。更新小程序时在 `mini` 目录运行 `npm run build`，等出现「小程序已同步并校验」再编译，导入目录始终为 `mini/dist/build/mp-weixin`。已导入的旧项目若在本地设置中开启了热重载，关闭后再编译。见[复测记录](docs/VERIFICATION.md#mp-build)。

**模拟器能滚动却点不动时**，若排版正常但远控仍丢点，试用模拟器下方的双窗口图标切到独立窗口，保持原手机机型。若显示网络中断，先查本机 `http://127.0.0.1:18080/api/v1/health`，服务未启动时运行 `启动劳纪通.cmd`。手机测试还需确认手机能访问电脑 WLAN 地址的服务。

生产构建：
```powershell
cd web  ; npm run build          # 产物 web/dist（/api 反向代理到后端，/covers、/campus.jpg 为静态资源）
cd mini ; npm run build          # 产物 mini/dist/build/mp-weixin
cd mini ; npm run build:h5       # 产物 mini/dist/build/h5
cd server; go build -o bin/laoji-api.exe ./cmd/api   # 预编译二进制已随包提供
```
部署提示：`web/dist` 与 `mini/dist/build/h5` 可挂到同一 HTTPS 域名下（`/api/v1` 反代到 Gin），参考 `deploy/ENVIRONMENT.md` 与服务端 `server/README.md` 的环境变量（`LJT_ADDR`、`LJT_DATABASE_URL`、`LJT_REDIS_ADDR`、`LJT_QR_TTL_SECONDS` 等）。地图为可选增强：设置 `LJT_AMAP_JS_KEY`（浏览器加载底图）、`LJT_AMAP_WEB_KEY`（仅服务端调用搜索/逆地理编码）与 `LJT_AMAP_SECURITY_CODE`（高德 JS API 2.0 安全密钥，仅由 Go 服务端 `/_AMapService/*path` 代理注入）；`/maps/config` 返回 `{enabled,key,service_host,coordinate_system,storage_system,provider,message}`，不下发 Web 服务 Key 与安全密钥。三个变量齐全才启用，缺失时 `enabled:false`，编辑器回退为校区坐标预设 + 手动经纬度。本机由 `.tools/amap.local.ps1` 提供，**不进入源码、文档与交付 ZIP**。

## 4. 演示账号与种子数据

统一密码 `demo123`，登录接口 `POST /api/v1/sessions`；角色只由服务端令牌决定，无前端角色切换接口。

| 账号 | 角色 | 姓名 | 说明 |
|---|---|---|---|
| `admin` | 管理员 | 学院管理员 | 活动管理、带队指派、现场签到、劳动核实、认定审核、统计与导出 |
| `stu1` | 学生 | 林晓满 | 222 分钟；已报名正在签到的 `A-LIVE1`，可体验现场签到 |
| `stu2` | 学生 | 苏明远 | 375 分钟 + 缺签退历史 `A-B01`（375 → 补录 105 → 480 → 授分 → 更正 90 → 465 待复核/撤销） |
| 扩展 | — | — | `host2`（跨院隔离）、`s01–s06`、`c01–c30`（数据组 C：27 正常 + 3 异常）、`d01–d05`（机电学院） |

种子数据（相对启动日 D，位于当前学期 2026-2027-1，规则 `DEMO-1`：满 480 分钟认定 0.50 学分）包含：6 场未来可报名活动（渭庄社区清扫、校园花圃养护、图书馆书架整理、操场清洁、食堂志愿服务、自行车整理）、满员/相邻/交叠/已撤销/草稿样本、1 场正在签到的 `A-LIVE1`（默认 6 位现场码模式）、历史 5 场（含 `A-B01` 缺签退与 `A-C01` 30 人批量样本）、空班 `24工商1班`、上学期跨期样本。核验方式默认 `code`；`A-103`/`A-106`/`A-109` 设为 `qr` 动态二维码，其余为 6 位现场码。完整字段与初始口径见 [server/README.md](server/README.md) §2–3。

## 5. 功能范围（已实现）

- **统一管理端** 用 `admin` 登录，管理本院活动、审核与学分。原 `host`、`audit` 账号保留原权限，供旧数据和接口兼容测试使用。
- **带队指派** 在「活动管理」打开已发布、未结束的活动，点「指派带队人」，按姓名、班级或账号多选本院学生，保存名单。可用新建的空场次测试 `stu2` 和 `s01`。已报名本场或同期另有安排时，整次变更取消。
- **学生端** 在「我的 → 我的活动」查看自己负责的场次，进行中和待开始的场次可进入现场管理，历史场次只读。没有带队安排时隐藏入口。前台每 4–4.5 秒同步，重新进入页面也会拉取。学生只能管理本场签到和签退，不能查看其他学生记录、审核或授分。管理员移除一人后，旧码失效，其他带队人可继续发码。
- **活动组织与报名**：草稿保存、必填校验（含发布必填定位围栏：场地纬度/经度 WGS84 与半径 30–500 米，默认 150）；编辑抽屉内嵌高德地图选点（搜索地点 450ms 防抖、点击地图或拖动图钉选点、围栏圆随半径联动、校区坐标预设与“使用当前定位”、地址逆解析回显；搜索/逆地理编码走服务端 `/maps/search`、`/maps/regeo` 代理，Web 服务 Key 不下发，错误不回显密钥）；发布/撤销（原因回读）/开场/切换签退/提前或到期结场；名额与时段冲突（左闭右开、相邻可连报）在数据库行锁下判定；重复请求幂等，50 人并发抢 1 席仅 1 人成功。
- **现场考勤（两种方式严格分离）**：活动字段 `attendance_mode` ∈ `code`（6 位现场码，默认）| `qr`（动态二维码），互不通用；`POST /activities/:id/rounds` 按方式只返回其一——`qr` 返回 `{method:"qr", qr_payload:"ljt|qr|2|<活动>|<in|out>|<轮次>|<令牌>", ttl_seconds:15,...}`（`LJT_QR_TTL_SECONDS`，24 字节随机令牌），`code` 返回 `{method:"code", code:"6 位数字", ttl_seconds:60,...}`（`LJT_CODE_TTL_SECONDS`），另一种字段不出现。新轮次、切换阶段、关闭、切换方式均作废旧轮次；QR 旧轮次有效令牌返回 `EXPIRED_CODE`（不罚），伪造/错场/错令牌返回 `QR_INVALID`（计入 5 次失败锁 60 秒），code 错码为 `CODE_INVALID`；方式不匹配返回 `409 METHOD_MISMATCH`。单人单阶段一次，同轮重复取码保持不变；学生端底栏居中「签到/签退」快捷入口按活动方式自动进入输码卡片或扫码页（扫码仅相机，H5 以浏览器相机解码等效）；投屏与手机「现场管理」只显示场次、方式、二维码/现场码、倒计时与已签/未签人数，不含学生姓名；Redis 故障时码服务返回 503，已写入数据可读，恢复后新码可用、旧码不复活。
- **定位验证与防作弊**：签到与签退均须携带现场定位（lat/lng/accuracy，WGS84）与设备标识；高德地图展示的 GCJ-02 坐标只在 `web/src/amapGeo.js` 边界与 WGS84 互转（`wgs84ToGcj02` / 8 次迭代 `gcj02ToWgs84`），入库、围栏与 Haversine 计算始终为 WGS84；服务端用 Haversine 独立计算到场地中心的距离，精度须在 1–80 米，容差 `min(精度/2, 20 米, 半径/2)`，超出围栏/精度异常/缺定位/缺设备/同设备多账号/相邻定位瞬移（>1 公里且 >300 km/h）一律拒绝并写入拦截记录，不写考勤事件；连续 8 次拦截暂停 60 秒。设备标识仅存 SHA-256 摘要；学生端活动数据不返回精确场地坐标；`/state` 仅返回距离、精度、状态与最近拦截记录。定位只作辅助到场证据——被拦截不处罚、不改变记录状态，漏记仍走申请核对→管理员填写依据→学院认定/更正。详细规则、阈值与残余风险见 [research/geo-anticheat.md](research/geo-anticheat.md)。
- **任务确认与核对单**：管理员按名单确认“已完成/未完成（注明原因）”；缺签到/缺签退/零分钟/未完成隔离为异常；学生可对异常、退回、已认定结果提交核对申请（同一记录仅一个在途单、同单号复用、退回补充保留历史）；管理员填写实际区间与核实依据送审。
- **学院认定、更正与学分**：正常件可批量认定（混入异常或任一版本过期整批 409 拒绝，无半批写入）；异常件逐条通过/退回/不予认定（不予认定需理由）；更正先预览（单场分钟、学期累计、学分状态、记录状态前后值）再提交；已授分所依赖记录被更正时学分转“待复核”，复核后重新确认或撤销，旧决定与依据全程可查；单学期最多一次 0.50 学分。
- **计算口径**：统一服务器时间（Asia/Shanghai），有效区间 = 原始/核实区间 ∩ 计划时段 ∩ 提前结束时刻，逐场向下取整到分钟，不跨段拼凑；示例 13:55–16:04 → 120 分钟、14:07:30–15:52:15 → 104 分钟、提前至 15:20 结束且 14:00 入 → 80 分钟。
- **统计与导出**：班级汇总（含名册零记录与空班“—”，达标率=去重达标/名册）、学生明细、活动统计；`/reports/terms` 与 `/reports/activities` 导出 UTF-8 BOM CSV（含导出批次、时间、演示标志、规则版本，文本转义防公式注入），同快照下汇总分钟 = 学生有效分钟之和 = 活动明细分钟之和；网页统计页直接读取同一报表接口并按班组筛选。
- **双端界面（深薄荷绿 + 暖白，行业化布局与文案）**：按 Apple HIG 与同类 App 惯例自查并重做：学生端登录（品牌插画 + 演示账号卡片）、活动广场（学期进度卡、待处理提醒、封面/搜索/筛选、定位核验标签、我的劳动分组）、活动详情（封面头卡与事实行、劳动任务/完成标准/补充安排/考勤与认定独立板块、现场核验方式、可点开定位规则、底部单入口「输入现场码」或「扫码签到/签退」）、签到/签退页（全屏地图 + 居中白色小卡；6 格输码或扫码引导；定位状态/越界拦截面板可重试或查看人工核对说明；成功回执含活动信息、定位核验与「已同步到我的劳动」；已报名未开场/无待办为空态或列表，无刷新按钮，改为自动轮询 + 下拉刷新 + 可点卡片/空态链接）、现场管理（活动详情模糊背景 + 居中独立白卡：现场码/动态二维码、每 15/60 秒刷新提示、剩余秒数 + 已签/未签高密度信息条、进度条、切换签退/开场签到）、个人信息（渐变页头、资料卡、学籍/账号分组、隐私提示）、申请核对（活动卡、三步流程、实际参与时段、情况说明与快捷填入、按账号草稿）、劳动记录（有效区间条与扣减原因、定位距离/精度、拦截列表、处理历史）；加载动画 `Sprout` 抽芽；短确认居中、富内容底部工作单。网页端：统一管理登录、工作台、活动管理、新建/编辑抽屉（字段级校验与聚焦、现场核验方式单选、内嵌高德地图选点与围栏）、现场名单抽屉（单行统计条、现场设置居中卡片、投屏全屏舞台：模糊封面 + 左侧信息 + 右侧白卡）、劳动核实/认定抽屉、结果预览居中卡片、学期统计与导出。

## 6. 测试与验收（可复跑）

```powershell
# 后端：单测 + 真实 PG/Redis 集成测试（自动使用独立库 laoji_test 与 Redis db1）
cd server; go vet ./...; go test ./internal/app -count=1 -v

# 双端链路的独立验收库（每次新建 laoji_qa_<时间戳> 库，不触碰演示库）
powershell -NoProfile -ExecutionPolicy Bypass -File .\qa\start.ps1 -Port 19276   # 启动独立验收实例
$env:QA_PORT='19276'
node qa/flow.mjs case        # 缺签退 375→480→授分→更正 465→待复核→撤销 + 导出对账（学生小程序 + 网页双端）
node qa/flow.mjs life        # 网页新建 2 分钟短场次 → 小程序报名/签到/签退 → 结场确认 → 批量认定（真实等待 60 秒）
node qa/batch.mjs            # 组 C 混批拒绝、旧版拒绝、27 人 3240 分钟、异常 3 条不入账、T16/T17/T21
node qa/consistency.mjs laoji_qa_<时间戳>   # 50 并发抢 1 席、相邻/交叠、幂等、越权、撤销回读、零记录名册
node qa/final-shots.mjs      # 干净演示库上重拍 docs/screenshots/web-*.png
node qa/shots.mjs final stu2 # 学生端 H5 截图（390×844）
node qa/layout.mjs           # 1440/1280/390 版式巡检
node qa/wechat.mjs           # 微信开发者工具（游客模式，端口 9426）运行期核对：登录→首页→详情→记录
node qa/extra-checks.mjs     # 补充回归：新建活动字段级校验与聚焦、已认定记录发起更正入口、更正预览接口
node qa/geo-checks.mjs       # 定位验证与防作弊：围栏校验/边界容差/越界与低精度拦截/同设备多账号/瞬移/高德地图选点/双端界面证据
node qa/recovery.mjs chromium|webkit  # 弱网回执恢复：提交前断网/已写入回执丢失/不自动重发/跨标签换号（Playwright 拦截网络）
node qa/keyboard.mjs         # 键盘可访问性：Tab/Space/Enter、弹窗焦点循环、Esc、返回关层、横屏放大（Chrome + WebKit）
node qa/zero-arrivals.mjs    # 零到场：1 人报名 0 人签到，名单/投屏 0/0、导出 1 条 0 分钟
node qa/hig.mjs recheck      # 60 组页面尺寸、溢出、底栏热区与高对比回退复核
node qa/leader.mjs           # 学生带队 + 投屏：方式分离、15 秒轮换、撤权清码、4 报名 3 签到 1 签退人数口径
node qa/wechat-open.mjs home|detail|record   # 把开发者工具模拟器停在指定页面（文档截图用）
```

说明：`qa/start.ps1` 端口可选 19276–19280；各脚本通过 `QA_PORT` 指向对应实例。`flow.mjs`、`batch.mjs`、`consistency.mjs`、`extra-checks.mjs` 会改动验收库数据，`geo-checks.mjs` 也会写入考勤与拦截记录，请始终用一次性新库；`geo-checks.mjs` 需要 Playwright 的浏览器定位注入（H5 在 `127.0.0.1` 安全上下文下运行）。

最近一次本机执行结果（2026-12-24 01:00–01:45，详见 [docs/VERIFICATION.md](docs/VERIFICATION.md)）：
- `go vet ./...` 无告警；`go test ./internal/app -count=1 -v`：**28/28 通过**（`ok laojitong/internal/app 9.420s`），新增 `TestAMapServiceProxyInjectsJSCode`、`TestAttendanceModesSeparateAndQRCodeAntiReplay`、`TestStudentFieldLeader`，并更新发布后现场设置/范围调整与二维码 15 秒轮换断言（日志 `output/acceptance/go-test.log`）。
- 在 `qa/start.ps1` 全新独立库（19280，每次重启即新库）上逐项通过：
  - `qa/attendance.mjs`：现场码单入口 → 错码不落库 → 6 位码签到成功回执 → 发布者切动态二维码并切换签退 → 异场二维码拦截 → 15 秒动态二维码签退成功 → 切回现场码无待办为空态；`method` 记录 `['manual','manual','scan']`，0 pageerror。
  - `qa/leader.mjs`：指定 stu2 带队 → 现场码模式只显示 6 位码且与接口一致 → 发布者切 `qr` 后只显示二维码、`ttl_seconds=15` 并轮换画面 → 切换签退重签 → 撤回授权立即清码；0 pageerror。
  - `qa/flow.mjs case` 与 `qa/flow.mjs life`：缺签退核对/授分/更正链路 480→465→pending→revoked 对账通过；完整现场链路真实等待 127 秒完成签到/签退/结场/确认/批量认定（新增 1 分钟），0 pageerror。
  - `qa/batch.mjs`、`qa/consistency.mjs`：混批/旧版本整批拒绝、组 C 27 人 3240 分钟 + 3 异常不入账；50 并发仅 1 成功、相邻可报/交叠拒绝、幂等、越权隔离、撤销回读。
  - `qa/extra-checks.mjs`：空表单 7 项字段级校验并聚焦「活动名称」；已认定记录更正入口与 120→110 / 465→455 预览。
  - `qa/geo-checks.mjs`：定位防作弊 A/B1–B4（发布后现场范围与核验方式可调、履约字段锁定、学生端隐藏坐标、容差 154 米通过/160 米拒绝、越界/低精度/缺设备/同设备多账号/8.3 公里瞬移/连续拦截 429）+ C1–C3（高德地图选点、名单定位列、投屏「输入现场码签到 · 须在场地 150 米内定位」、审核拦截明细、H5 远端拦截→现场签到回执→记录页定位证据）。
  - `qa/ui-polish.mjs`：1440/1280/390/320/430 网页登录与工作台、手机个人页/草稿恢复/筛选/空态无横向溢出、0 pageerror。
- 视觉与弹窗量测：`tmp-dialog-check` 实测「现场设置」居中卡片在 1280×768 与 1440×900 下完整可见（top=28/bottom=740；top=94/bottom=806，无内部裁切、footer 可见），认定预览 `pvDialog` 居中（483px 高）；390/320/430 与 320×568 矮屏现场管理、等待/空态截图无溢出。
- 仍属未实测：真机微信相机扫码/定位权限、真实弱网/断网、公网 HTTPS、3 名独立试用者、对照计时、跨机复现；本轮未重新打开微信开发者工具（9426 未连接），最终 `mp-weixin` 构建产物已重新生成并保留 `libVersion 3.17.4` 与真实演示 AppID，开发者工具运行期核对为 2026-12-23 历史结果，不代表最终文案构建。

**2026-12-24 下午补测（最新，详见 `docs/VERIFICATION.md` §0.5）**：
- `go vet ./...` 无告警；`go test ./internal/app -count=1 -v`：**29/29 通过**（新增 `TestAttendanceSource`、导出混合来源断言；种子考勤历史备注按方式标注）。
- `qa/attendance.mjs`、`qa/leader.mjs`、`qa/hig.mjs recheck`（`views 60 issues []`）、`qa/zero-arrivals.mjs`、`qa/geo-checks.mjs`、`qa/flow.mjs case`、`qa/batch.mjs`、`qa/consistency.mjs`、`qa/extra-checks.mjs` 在全新验收库通过；`qa/recovery.mjs chromium`、`qa/recovery.mjs webkit`、`qa/keyboard.mjs` 通过（H5 断网/慢网模拟，Chromium + WebKit）；`LJT_UI_HOST=192.168.1.70 node qa/ui-polish.mjs` 通过。
- 修复：弱网回执丢失恢复与跨标签换号隔离；H5 键盘可访问性与弹窗返回自动关闭；横屏放大字号按钮裁切；导出时间来源按签到/签退原始事件生成；种子历史备注与导出不一致。
- 仍未实测：真机弱网/切后台/相机扫码/定位权限、读屏与真实软键盘、微信开发者工具自动化（9426 未开启）、真实 Redis 故障演练、3 名独立试用者。
- 小程序端修复（下午）：`mp-weixin` 启动时在候选地址中自动探测可用 API（主地址 `VITE_API_ORIGIN`、备用 `VITE_API_ORIGINS`、`127.0.0.1` 与已记住地址），WLAN 地址 DHCP 变动时不再停在启动页；首页加载动画居中；底栏滑块不拦截点击、签到/签退入口防连点与失败提示、当前标签点击刷新。开发者工具模拟器复核首页、签到页正常（`docs/screenshots/wechat-devtools-attendance-20261224.png`）。

## 7. 演示素材与许可

- 活动封面为 Wikimedia Commons 的公开照片（CC BY / CC BY-SA），仅作演示占位，**不是莆田学院实景**；按标题关键词映射到本地文件（`web/src/store.js` 的 `coverOf()`、`mini/src/service.js` 的 `cover()`）。逐张署名、许可与来源页见 [docs/IMAGE_SOURCES.md](docs/IMAGE_SOURCES.md)。
- `campus.jpg` 为 AI 生成的校园劳动插画（项目自用）；标志为自绘 SVG。
- 场地定位坐标：入库与围栏为 WGS84；两校区中心为 OpenStreetMap 公开数据的近似值（© OpenStreetMap contributors，ODbL 1.0），其余场地为演示偏移，**不是校园测绘数据**。网页编辑器的地图与地点搜索由高德开放平台提供（GCJ-02，底图与 POI 数据版权归高德所有），两校区附近可检索到“莆田学院紫霄校区”等真实 POI；密钥只在运行环境与本机 `.tools/amap.local.ps1` 中，缺失时自动降级为预设坐标/手动经纬度。
- 配色与字体参考（不复制任何品牌资产）：暖纸底 + 单一深松绿主色、状态色仅用于语义（参考 Airbnb 对单一强调色的克制使用与 Linear 的近无彩色 + 单一 accent 思路）；字体沿用 Apple 系统字体栈（SF Pro / PingFang SC）与宋体字标的编辑式对比；按钮圆角、按压反馈、底部工作单与触控目标按 Apple HIG 自查（44pt 触控区、对比度、减弱动效、安全区）。
- 第三方前端依赖许可原文在 `docs/licenses/`；调研阶段引用的开源项目仅作分析，未复制其代码。

## 8. 已知限制与说明

- **模拟规则**：`DEMO-1`（480 分钟 → 0.50 学分，单学期一次）仅用于演示跨门槛与更正复核链路，未检索到莆田学院公益劳动专项学分公开原文，不得当作校规。所有姓名、活动、记录、地点细节均为虚构或演示占位。
- **运行环境**：单学期、单学院范围（管理学院）、Asia/Shanghai、同日场次、固定演示口令；未接入学校统一身份认证、教务系统、真实消息订阅或人脸考勤；定位仅用于签到/签退瞬间的地理围栏校验，不做持续定位。
- **微信端**：2026-12-24 已重新构建 `mp-weixin`（约 1.4 MB，`project.config.json` 保留 `appid: wxa117629e3480e0db`、`libVersion: 3.17.4`），H5 构建约 1.7 MB；扫码协议已升级为 `ljt|qr|2|<活动>|<in|out>|<轮次>|<令牌>`（H5 相机解码等价路径由 `qa/attendance.mjs` 端到端验证）。2026-12-23 曾在微信开发者工具（游客模式）完成过运行期核对；本轮未重新连接开发者工具（自动化端口 9426 未开启），**最终文案与样式构建后的开发者工具/真机扫码、`getLocation` 授权与虚拟定位对抗均未实测**。
- **定位验证能力边界**：定位与设备校验只是辅助到场证据，不是唯一凭证、不会自动判缺勤或处罚；同设备多账号/虚拟定位（root、模拟位置 App、模拟器多开）/截屏转发/熟人代操作只能提高门槛，最终依赖带队人核实、学院审核与抽查。设备标识为客户端随机生成并持久化的软绑定（服务端只存 SHA-256 摘要），清缓存/换机可变化。已配置基础库 3.17.4 写入 `mp-weixin/project.config.json`（uni-app 重新构建后需保持该字段）。完整规则、阈值与残余风险见 [research/geo-anticheat.md](research/geo-anticheat.md)。
- **公网部署**：本机验收均为回环地址；正式提交前需按竞赛通知部署 HTTPS 域名、配置微信业务域名与体验成员，并在另一台电脑/真机复测。
- **兼容说明**：`server/bin/laoji-api.exe` 与 `mini/dist`、`web/dist` 为 Windows 本机构建产物；跨平台复现请按 README/`server/README.md` 重新构建。
- **素材与文档**：`research/` 为调研阶段 DeepSeek 工作流产出与汇总，部分结论（如外校规则）带前提，引用时以原文为准；`PRD.md`/`PLAN.md` 中“待工作组确认”的表述保留为过程记录。

## 9. 交付与提交清单（对应 PLAN 提交前核对）

- [x] 源码与运行说明（本 README、`server/README.md`、`deploy/ENVIRONMENT.md`）
- [x] 接口契约 `contracts/api.md`、产品与计划文档 `PRD.md` / `PLAN.md` / `RESEARCH.md` / `SCOPE.md`
- [x] 39 条验收用例与实测状态 `ACCEPTANCE.csv`（T01–T36 + T37–T39 现场核验分离/现场设置/文案与弹层规范）、验证记录 `docs/VERIFICATION.md`、定位防作弊调研 `research/geo-anticheat.md`
- [x] 最终截图 `docs/screenshots/`（2026-12-24 重拍）、设计与文案审查 `docs/UI-20261223.md`、素材来源与许可 `docs/IMAGE_SOURCES.md`、`docs/licenses/`
- [x] 录屏与答辩脚本 `docs/DEMO_SCRIPT.md`（按实际界面标签更新）
- [ ] 5 分钟内演示视频录制（建议按 `docs/DEMO_SCRIPT.md` 用干净演示库录制；本机未录制）
- [ ] 说明文档 DOCX 已随包提供；按策划案要求的统一基名归档、视频链接回填、仓库地址与评委访问方式、正式渠道提交与收件回执（由团队在提交日完成）
