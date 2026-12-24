# 劳纪通 · 服务端（Go/Gin + PostgreSQL + Redis）

劳纪通——校园公益劳动数智协同平台的完整后端实现，严格遵循 [`contracts/api.md`](../contracts/api.md)。
全部数据为**虚构演示数据**，认定规则标记为 `DEMO-1`（模拟规则），不代表任何学校真实成绩。

- 语言/框架：Go 1.27.5、Gin、pgx/v5（PostgreSQL 17）、go-redis/v9（Redis 8）
- 监听地址：`http://127.0.0.1:18080`，接口前缀 `/api/v1`
- 持久化：真实 PostgreSQL（默认 `postgres://laoji:laoji_local@127.0.0.1:55432/laoji`）+ 真实 Redis（默认 `127.0.0.1:56379`）
- 入口：`cmd/api/main.go`；业务实现：`internal/app/`；自动化测试：`internal/app/*_test.go`

## 1. 快速开始

开发环境（Go / PostgreSQL / Redis）由 `deploy/windows/` 下的脚本独立准备，本服务只读取环境变量。

```powershell
# 在 F:\ai软件\server 下（PowerShell）
. ..\deploy\windows\env.ps1                 # 把 go/psql/redis-cli 加入当前会话 PATH（可选）
go build -o bin\laoji-api.exe .\cmd\api     # 编译（依赖见 go.mod / go.sum）
.\bin\laoji-api.exe                         # 启动；首次启动自动建表并写入演示数据
```

```bash
# Git Bash 等价命令
cd "F:/ai软件/server"
export PATH="/f/ai软件/.tools/go/bin:$PATH"
go build -o bin/laoji-api.exe ./cmd/api
./bin/laoji-api.exe > logs/api.log 2>&1 &
curl -s http://127.0.0.1:18080/api/v1/health
```

启动行为：

1. 等待 PostgreSQL 就绪（最长 60 秒）；执行幂等建表（`CREATE TABLE IF NOT EXISTS ...`）。
2. `LJT_AUTO_SEED=true`（默认）且数据库为空时，在**单个事务**内写入全部演示数据。
3. 若当前学期没有未结束的 `in/out` 场次，自动补一场“正在签到”的现场场次（`EnsureLiveSample`），保证任何时候演示都有一场可扫码的现场活动；如果已有未结束场次（如种子里的 `A-LIVE1`）则跳过。
4. Redis 暂不可用**不会**阻止启动：读接口与已写入数据照常可用，动态码相关接口返回 `503 CODE_SERVICE_UNAVAILABLE`，Redis 恢复后自动可重新开码。
5. 后台每 15 秒巡检一次超窗场次自动结场（任何读写请求也会触发同一幂等结场逻辑，因此即使没有后台任务也不会漏结场）。

### 环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `LJT_ADDR` | `127.0.0.1:18080` | 监听地址 |
| `LJT_DATABASE_URL` | `postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable` | PostgreSQL 连接串 |
| `LJT_REDIS_ADDR` | `127.0.0.1:56379` | Redis 地址 |
| `LJT_REDIS_PASSWORD` | 空 | Redis 密码 |
| `LJT_REDIS_DB` | `0` | Redis 逻辑库 |
| `LJT_REDIS_PREFIX` | `ljt:` | 本服务写入 Redis 的键前缀 |
| `LJT_CODE_TTL_SECONDS` | `60` | 6 位现场码有效期（同一轮次内短码保持不变） |
| `LJT_QR_TTL_SECONDS` | `15` | 动态二维码令牌有效期（每轮 15 秒自动轮换） |
| `LJT_CODE_MAX_FAILURES` | `5` | 同一学生同场连续错码上限 |
| `LJT_CODE_LOCK_SECONDS` | `60` | 达到错码上限后的暂停秒数 |
| `LJT_SESSION_TTL_HOURS` | `168` | 登录令牌有效期 |
| `LJT_AUTO_SEED` | `true` | 空库时写入演示数据并维护现场场次；非演示环境可设为 `false` |
| `LJT_TZ` | `Asia/Shanghai` | 业务时区（时区数据已内嵌进二进制 `time/tzdata`） |
| `LJT_CORS_ORIGINS` | `*` | 允许的跨域 Origin，逗号分隔或 `*` |
| `LJT_AMAP_JS_KEY` | 空 | 高德 Web 端 JS API Key（仅经 `/maps/config` 下发给已登录浏览器加载底图；缺失则地图降级，搜索同伴不可用） |
| `LJT_AMAP_WEB_KEY` | 空 | 高德 Web 服务 REST Key（**仅服务端使用**，用于 `/maps/search` 与 `/maps/regeo`；永不下发、不写日志、错误不回显） |
| `LJT_AMAP_SECURITY_CODE` | 空 | 高德 JS API 2.0 安全密钥（**仅服务端使用**，由 `/_AMapService/*path` 代理注入 `jscode`；不下发、不写日志） |

地图为可选增强：三个变量（JS Key / Web 服务 Key / 安全密钥）任一缺失时 `GET /maps/config` 返回 `enabled:false`，网页编辑器与 H5 自动降级。本机将三个变量写入 `.tools/amap.local.ps1`（由 `deploy/windows/env.ps1` 自动加载，不随源码/文档/交付包分发）。

## 2. 演示账号

统一密码 `demo123`。`POST /sessions {account,password}` 返回 `{token,user}`，后续请求带 `Authorization: Bearer <token>`。

| account | 角色 | 姓名 | 学院 / 班级 | 用途 |
|---|---|---|---|---|
| `admin` | admin 管理员 | 学院管理员 | 管理学院 | 统一管理本院活动、多人带队、核实、认定、统计与学分 |
| `host` | host 原发布者 | 陈立行 | 管理学院 | 全部演示活动、现场场次、历史与纠错样本的负责人 |
| `audit` | audit 学院审核人 | 周文清 | 管理学院 | 认定、更正、授分、导出（仅本院） |
| `stu1` | student | 林晓满 | 管理学院 24会计1班 | 正常学生：已认定 222 分钟 + 1 场正在签到的有效报名 |
| `stu2` | student | 苏明远 | 管理学院 24会计1班 | 375 分钟（120+120+135）+ 昨日缺签退历史 `A-B01`（演示 375→480→465） |
| `host2` | host 带队人（扩展） | 郑海峰 | 机电学院 | 跨院隔离样本 `A-D01` 的负责人 |
| `s01`–`s06` | student（扩展） | 虚构姓名 | 24会计1班 / 24会计2班 | s01 已占满员场次；s03 有历史与待认定记录；s05 上学期已授分（跨学期样本） |
| `c01`–`c30` | student（扩展） | 虚构姓名 | 25电商1班 | 数据组 C：30 人名单（27 正常 + 3 异常） |
| `d01`–`d05` | student（扩展） | 虚构姓名 | 机电学院 24机电1班 | 跨院隔离 / 零记录学生 |

管理端演示使用 admin。原 host 和 audit 保持原有权限，用于兼容性验收。无公开角色切换接口，角色只由令牌决定。

## 3. 种子数据（单学期，相对启动时刻生成）

- **学期**：按启动日期推导（8 月起为第一学期），如 `2026-2027-1`；`start_date=今日-30天`、`end_date=今日+60天`；规则 `DEMO-1`：`target_minutes=480`、`credit_hundredths=50`（0.50 学分，单学期最多一次）。
- **历史学期**：`2025-2026-2`（`DEMO-0`）含 `A-OLD1`（s05 已获批 480 分钟并授分），用于验证“跨学期不串账、旧规则结果不漂移”；`/state` 与报表只统计当前学期。
- **学院**：`COL-MGMT 管理学院`（演示主学院，38 名在册学生）、`COL-MECH 机电学院`（5 人）。班级：24会计1班(6)、24会计2班(2)、25电商1班(30)、24工商1班(0，空班)、24机电1班(5)。

### 3.1 活动样本（当前学期）

| id | 标题 | 状态 | 时间（相对启动） | 名额 | 说明 |
|---|---|---|---|---|---|
| `A-101` | 渭庄社区清扫 | published | D+2 14:00–16:00 | 30 | 六场未来可报名之一 |
| `A-102` | 校园花圃养护 | published | D+3 09:00–11:00 | 20 | 同上 |
| `A-103` | 图书馆书架整理 | published | D+4 14:30–16:30 | 25 | 同上 |
| `A-104` | 操场清洁 | published | D+5 08:30–10:30 | 40 | 同上 |
| `A-105` | 食堂志愿服务 | published | D+6 11:00–13:00 | 15 | 同上 |
| `A-106` | 自行车整理 | published | D+7 15:00–17:00 | 20 | 同上（前六场截止时间=开始时间） |
| `A-107` | 校园文明引导 | published | D+2 08:00–10:00 | 1 | s01 已报名 → 满员 |
| `A-108` | 档案室整理 | published | D+3 14:00–16:00 | 20 | c01 已报名 |
| `A-109` | 教学楼走廊清洁 | published | D+3 16:00–17:00 | 20 | 与 A-108 首尾相接，可连报 |
| `A-110` | 校园秩序维护 | published | D+3 15:00–17:00 | 20 | 与 A-108 时段重叠，报 c01 触发 `TIME_CONFLICT` |
| `A-CAN1` | 校外劳动实践 | cancelled | D+5 09:00–11:00 | 20 | 原因“场地临时维修，活动取消，请改报其他场次”；s02 原报名状态 cancelled，不占名额、不生成记录 |
| `A-DRAFT1` | 社区书屋整理 | draft | — | 0 | 本院管理员与原发布者可见的未完成草稿 |
| `A-LIVE1` | 图书馆志愿引导 | in | 启动时刻-5min ~ +55min | 20 | 种子现场场次：stu1、s02、s04、c02 已报名，其中 s02/s04/c02 已签到，stu1 未签到可直接演示扫码签到 |
| `A-H01` | 社区环境清洁（九月） | closed | D-25 14:00–16:00 | 30 | stu2 获批 120 |
| `A-H02` | 校园绿化养护（十月） | closed | D-18 09:00–11:00 | 25 | stu2 获批 120 |
| `A-H03` | 图书馆书架整理（十一月） | closed | D-10 14:00–16:30 | 25 | stu2 获批 135（14:00:20–16:15:40） |
| `A-H04` | 校园清扫（十二月） | closed | D-6 14:00–16:00 | 30 | stu1 获批 120；s03 获批 120 |
| `A-H05` | 食堂秩序维护 | closed | D-4 11:00–13:30 | 20 | stu1 获批 102（11:05:00–12:47:30 = 6150 秒，向下取整） |
| `A-B01` | 渭庄社区清扫 | closed | D-1 14:00–16:00 | 30 | **stu2 漏签退**：13:55:10 签到、无签退、带队已确认完成 → `exception/缺签退`；s03 正常 `ready`（建议 120） |
| `A-C01` | 校园公共区域清扫 | closed | D-1 09:00–11:00 | 40 | **数据组 C**：25电商1班 30 人，c01–c27 `ready`（各 120 分钟，合计 3240）；c28 缺签退；c29 缺签到和签退（任务未确认）；c30 未完成任务（中途离岗）→ 3 条 `exception` |
| `A-D01` | 教学楼周边环境整理 | closed | D-1 15:00–17:00 | 30 | 机电学院（`host2`）；d01–d03 已获批 120，d04/d05 零记录；对管理学院账号不可见 |

> 吉位约定：`D` 为启动当天（Asia/Shanghai）。`A-LIVE1` 在计划结束 + 15 分钟签退窗口后会被自动结场；重新启动服务时 `EnsureLiveSample` 会补一场新的“正在签到”场次（标题相同、新编号）。

### 3.2 种子数据的初始口径（可直接核对）

- `stu1`：222 分钟（120+102），`below`，另有 `A-LIVE1` 有效报名（未签到）。
- `stu2`：375 分钟（120+120+135），`below`，`A-B01` 状态 `exception`（缺签退、`out_at=null`、`suggested=0`）。
- `s03`：120 分钟；`A-B01` 待认定（`ready`，建议 120）。
- 25电商1班：全员 0 分钟 `below`，30 条 `A-C01` 记录（27 `ready` + 3 `exception`）。
- 24会计1班：应统计 6 人，已达标 0，已授分 0，待复核 0，有效分钟合计 717，达标率 0.0%。
- 24工商1班：应统计 0 人，达标率 `—`。
- `s05` 本学期 0 分钟 `below`（上学期 480 分钟已授分记录保留在历史学期，不进入本学期统计）。

## 4. 接口清单

统一前缀 `/api/v1`；除 `/health`、`/sessions` 外都需要 `Authorization: Bearer <token>`。
请求与响应均为 JSON（报表默认 CSV）；**无外层 data**；空集合返回 `[]`；时间为带时区的 ISO8601（`2026-12-22T14:00:00+08:00`），缺失为 `null`。

| 方法与路径 | 角色 | 说明 |
|---|---|---|
| `GET /health` | 公开 | `{ok,service,rule_version,server_time,pg,redis}` |
| `POST /sessions` | 公开 | `{account,password}` → `{ok,token,user,term,rule,server_time}`；`Idempotency-Key` 可选（带了就按幂等处理） |
| `GET /me` | 已登录 | 当前用户 + 学期 + 规则概要 |
| `GET /state` | 已登录 | 完整可见数据：`{user,server_time,activities,records,students,term,rule}`（先执行超窗自动结场） |
| `GET /maps/config` | 已登录 | 地图配置：`{enabled,key,service_host:"/api/v1/_AMapService",coordinate_system:"gcj02",storage_system:"wgs84",provider:"amap",message}`；`enabled:false` 表示 JS Key / Web Key / 安全密钥未配齐；不返回 Web 服务 Key 与安全密钥 |
| `GET /_AMapService/*path` | 公开（GET） | 高德 JS API 2.0 服务代理：仅允许 `/v3/`、`/v4/`；剔除客户端 `jscode` 并注入服务端 `LJT_AMAP_SECURITY_CODE`；`/v4/map/styles` 转发 `webapi.amap.com`，其余 `restapi.amap.com`；未配置 503 `MAPS_UNAVAILABLE`，非法路径/方法 404/405 |
| `GET /maps/search?keywords=&city=莆田` | 已登录 | 服务端代理高德 POI 文本搜索：`{items:[{id,name,address,district,city,province,lng,lat}],count,query,city,source}`（最多 8 条，GCJ-02；`keywords` 1–40 字，`city` 默认莆田）；422 `VALIDATION_ERROR`、503 `MAPS_UNAVAILABLE`/`MAPS_QUOTA`、502 `MAPS_AUTH_ERROR`/`MAPS_UPSTREAM` |
| `GET /maps/regeo?lng=&lat=` | 已登录 | 服务端代理高德逆地理编码：`{address,lng,lat,source}`（GCJ-02 入参）；坐标范围校验失败 422，其他错误码同上 |
| `POST /activities` | host | 创建活动；`publish:true` 时做完整发布校验 |
| `PATCH /activities/:id` | host(本人) | 修改；必须带 `version`；草稿可改任意字段并可直接 `publish:true`；`published`/`in`/`out` 仅可改 `notes` 与现场设置 `attendance_mode/geo_lat/geo_lng/geo_radius_m`（校验范围，切换方式立即停旧码，写审计 `activity_field_settings`），`title/campus/place/task/standard/capacity/start_at/end_at/deadline` 仍 `409 FIELD_LOCKED`；`closed/cancelled` 返回 `409 INVALID_STATE` |
| `POST /activities/:id/actions` | host(本人) | `{action:"publish"\|"cancel"\|"open"\|"switch_out"\|"close", reason, version}` |
| `PUT /activities/:id/enrollment` | student | `{active:true\|false}` 报名/退出 |
| `POST /activities/:id/rounds` | host(本人) | 生成/获取当前现场凭证（`{}`）：`code` 模式 → `{ok,activity_id,kind,method:"code",code:"6位",expires_at,round_id,reused,remaining_seconds,ttl_seconds:60,...}`（无 `qr_payload`）；`qr` 模式 → `{ok,activity_id,kind,method:"qr",qr_payload:"ljt\|qr\|2\|<活动>\|<in/out>\|<轮次>\|<令牌>",expires_at,round_id,...,ttl_seconds:15}`（无 `code`）；同轮复用同一凭证 |
| `POST /activities/:id/attendance` | student | `{kind:"in"\|"out", code:"6位现场码或完整 qr_payload", method:"scan"\|"manual", lat, lng, accuracy}` + 请求头 `X-Device-Id` → `{ok,id,event_id,kind,server_at,method,already,geo:{status,distance_m,accuracy_m,radius_m,tolerance_m}}`；`qr` 模式只接受 `method:"scan"`、`code` 模式只接受 `method:"manual"`，否则 `409 METHOD_MISMATCH`（定位/设备校验见 §5.7） |
| `POST /activities/:id/completion` | host(本人) | `{ids:[记录id], done:boolean, note}` 批量确认完成/未完成 |
| `POST /records/:id/case` | 见说明 | `{action:"submit"\|"return"\|"verify", start_at, end_at, note, version}` |
| `POST /decisions/preview` | audit | `{items:[{id,version}], action:"approve"\|"reject", reason}`；只计算不写库 |
| `POST /decisions` | audit | 同上；整批事务提交，任一行无效则整批不写 |
| `POST /credits` | audit | `{student_id, version, action:"grant"\|"revoke", reason}` |
| `GET /reports/terms` | audit | 学期汇总 CSV（UTF-8 BOM）；支持 `class_name`、`format=json` |
| `GET /reports/activities` | audit | 活动明细 CSV（UTF-8 BOM）；支持 `activity_id`、`class_name`、`format=json` |

所有响应带 `X-Request-Id`；错误响应为 `{code, message, request_id, field?, ...}`（中文提示）；写接口拒绝跨站无关字段等宽松处理（忽略未知字段）。

### 4.1 写入幂等（`Idempotency-Key`）

- 所有写请求（`POST`/`PUT`/`PATCH`，`/sessions` 除外）必须携带 `Idempotency-Key` 请求头，缺失返回 `422 VALIDATION_ERROR`（`field:"Idempotency-Key"`）。`/sessions` 可带可不带。
- 幂等以 `(账号, Idempotency-Key)` 为键存储在 PostgreSQL `request_keys`，与业务写入在**同一事务**中提交：
  - 同键同请求体重复提交 → 直接返回首次成功的响应（响应头 `Idempotent-Replayed: true`）；
  - 同键不同请求体 → `409 IDEMPOTENCY_KEY_REUSED`；
  - 失败请求（4xx/5xx）整体回滚、不占用请求键，修正输入后可用同一个键重试。
- 未携带幂等键（或换新键）的重复业务动作另有业务级幂等：重复报名/退出、重复签到/签退、重复授分、重复结场等都有明确结果。

### 4.2 关键响应字段

**Activity**（`state.activities[]` / 写入回执中的 `activity`）：
`id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status,count,joined,version,reason,closed_at,geo_radius_m`
+ 扩展只读字段：`owner_id,owner_name,college_id,college_name,term_id,pending_close,enrollment_state`；带队人与学院审核人额外可见 `geo_lat,geo_lng`（WGS84），学生端不返回精确场地坐标（草稿未填时为 `null`）。
- `status`: `draft|published|in|out|closed|cancelled`；`in`=签到阶段，`out`=签退阶段。
- `count`=当前有效报名数；`joined`=当前登录学生是否有效报名；`enrollment_state`=`active|left|cancelled|null`（撤销活动后学生仍能看到原报名状态与撤销原因）。
- `pending_close`=已过开始时间但仍 `published` 未开场的“未开展待处理”提示，带队人须 `close` 并填原因。

**Record**（`state.records[]`）：
`id,activity_id,student_id,name,class_name,in_at,out_at,completion,completion_note,status,suggested,minutes,version,case_note,proposed_start,proposed_end,verified_start,verified_end,evidence,reason,history:[{at,actor,action,note}]`
+ 扩展只读字段：`anomaly,activity_title,activity_status,case_id,case_state,decision_id,revision,effective_start,effective_end,time_source,activity_start_at,activity_end_at,geo_in,geo_out,geo_radius_m,geo_rejections,geo_rejection_count`。
- `geo_in/geo_out`：无对应考勤事件为 `null`；有事件时为 `{status:"ok"|"unrecorded", distance_m, accuracy_m, radius_m}`（不含原始经纬度）。
- `geo_rejections`：该记录最近至多 5 条被拦截的定位/设备校验尝试 `{at, kind, result, distance_m?, accuracy_m?}`；`result` ∈ `out_of_range|low_accuracy|missing_geo|invalid_geo|device_missing|device_shared|geo_jump`；`geo_rejection_count` 为总次数。
- `in_at/out_at`：服务端记录的原始签到/签退时刻（只在成功扫码/输码时产生，人工核实不改写它们；未采集为 `null`）。
- `completion`: `pending|done|fail`；`suggested`：当前建议分钟（核实区间优先、原始扫码其次；未完成/未开启/已结案为 0）；`minutes`：当前**有效**分钟（仅来自已生效的通过决定，其余为 0）；`time_source`：`scan|verified|""`（生效决定的时间来源）；`anomaly`：结场时标记的异常原因（保留备查）；`reason`：最近一次退回/不予认定/通过的理由。
- `status` 状态机见 §5.4。

**Student**（`state.students[]`）：`id,name,class_name,minutes,credit,version`。
- `minutes`=本学期当前有效分钟；`credit`=`below|eligible|granted|pending|revoked`；`version`=学分行动作乐观锁版本（任何影响学分状态/有效分钟/依据集合的变化都会递增）。

## 5. 业务规则与实现要点

### 5.1 DEMO-1 计算口径

```
计入起点 = max(区间起点, 计划开始)
计入终点 = min(区间终点, 计划结束, 提前结束时刻 closed_at)
有效分钟 = max(0, floor((计入终点 - 计入起点) 秒数 / 60))
```
- 先保留秒算整场再向下取整（例：14:07:30–15:52:15 = 6285 秒 → 104 分钟）；不拼接跨场碎片。
- 常规记录取两次有效扫码时刻；核实记录以带队核实并经学院通过的决定区间为准（核实区间仍受上式裁剪，如 15:20 提前结束且核实到 15:35 → 最多 80 分钟）。
- 缺端、逆序、零时长、非正区间、未完成、未确认、与本人已有有效时段重叠 → 判为异常，不进入批量认定；核实区间不改变活动计划上限。
- 学期累计 = 本人本学期各记录**当前有效版本**之和（不计建议值、不计待审、不计历史学期）。

### 5.2 活动状态机

```
draft --publish--> published --open--> in --switch_out--> out --close--> closed
published --cancel(开始前, 填原因)--> cancelled
published --close(开始时间已过, 填原因)--> closed（未开展，不生成考勤/记录，报名释放）
in/out --close(计划结束前须填原因; 结束后可空)--> closed
in/out 超过 end_at + 15 分钟 → 任意请求或后台巡检自动结场（幂等，closed_at=结场时刻, 停止所有动态码）
```
- 发布校验：标题 2–40 字、校区、集合点、任务、完成标准、名额 1–500 整数；定位围栏 `geo_lat∈[-90,90]`、`geo_lng∈[-180,180]`（不能为 0,0）、`geo_radius_m∈[30,500]`（默认 150；草稿可暂不填，发布必填）；`now < deadline ≤ start < end`；开始与结束同一自然日且在本学期内。
- 草稿允许不完整；发布（`publish:true` 或 `action:publish`）时校验必填；校验失败草稿保持不变。
- 发布后锁定影响履约的字段（标题/校区/集合点/任务/完成标准/名额/三个时间/场地纬度/场地经度/定位围栏半径），改动返回 `409 FIELD_LOCKED`（`field` 指出第一个）、仅 `notes` 可改；改期请新建活动。
- 开场窗口：`start_at - 15min ≤ now < end_at`；`switch_out`：`now ≥ start_at` 且未超过 `end_at + 15min`。
- 撤销（cancel）：仅 `published` 且未到开始时间；报名置 `cancelled`、删除未发生记录、释放名额与冲突约束、保留原报名行；学生端仍可见活动、原因与 `enrollment_state=cancelled`。
- 结场判定（对每个有效报名记录，顺序）：缺签到和签退 → 缺签退 → 缺签到 → 有效时长为零 → 未完成任务 → 未确认任务完成 → 与本人已有有效时段重叠 → `ready`。

### 5.3 报名与并发

- 加锁顺序：`students_term`（按 student_id 升序）→ `activities` 行 →（如需）`records`（按 id 升序）。报名/退出先锁学生学期行再锁活动行；并发抢最后席位时只有 1 人成功，其余 `409 FULL`。
- 冲突判定：与本人其他 `active` 报名且活动状态为 `published|in|out` 的活动按半开区间 `[start, end)` 求交叠；首尾相接（14–16 与 16–17）允许；冲突返回 `409 TIME_CONFLICT` 并附 `conflict:{activity_id,title,start_at,end_at,overlap_start,overlap_end}`。
- 已在有效报名中重复报名 → 幂等成功（`already:true`，返回原报名号与记录号）；退出后重新报名复用同一报名行、生成新记录号；重复退出幂等不再释放名额。
- 退出仅在 `published` 且 `now < deadline` 时允许，否则 `DEADLINE_PASSED` / `PHASE_CHANGED`；已开场不能退出。
- 报名状态只允许本院学生、非草稿活动；其他学院或草稿返回 `404 NOT_FOUND`。

### 5.4 核对单与记录状态机

```
active ──结场──> ready（正常待认定）或 exception（异常待核对）
exception/ready/returned/rejected/approved --submit(student)--> submitted
submitted --verify(host)--> verified        exception/ready/returned/rejected/approved --verify(host, 主动核实/更正)--> verified
submitted --return(host)--> returned         submitted|verified|returned(?) --return(audit)--> returned
returned --submit(student, 补充)--> submitted（复用同一单号与案件事件）
verified/returned --approve(audit)--> approved
ready|exception|verified|returned --reject(audit, 须理由)--> rejected（曾已生效的“更正被驳回”则保持 approved 旧值）
approved --verify(host, 补充新依据)--> verified（待复核，旧有效值保持不变）--approve--> approved（新版本替代旧版本）
```
- 核对单（`cases`）状态：`SUBMITTED → VERIFIED → RESOLVED`，可退回 `NEEDS_INFO` 再提交；驳回 `REJECTED`。部分唯一索引保证每记录最多一张在途单（`SUBMITTED/NEEDS_INFO/VERIFIED`）。每次提交/补充/退回/核实/审定都追加 `case_events` 原文与 `record_history`。
- `submit`：仅学生本人；`start_at < end_at`；说明 5–300 字；活动未结束（`active`）不允许；已有 `SUBMITTED/VERIFIED` 在途单返回 `409 CASE_PENDING`；对 `NEEDS_INFO` 单提交即“补充”，单号不变。
- `verify`：仅该活动带队人；必须填写核实起止（同一天、`start<end`）与依据文本；无依据不得核实；`verified` 状态不可重复核实；核实不校验是否完成，未确认完成的记录不能通过（`EXCEPTION_NOT_READY`），带队人可在 `verified` 状态继续补/改 `completion`。
- `return`：带队人只能退回 `SUBMITTED`；审核人可退回 `SUBMITTED` 或 `VERIFIED`；必须填原因（≤300 字）；退回后记录 `returned`，`reason`=退回原因，原建议与字段保留。
- 记录状态含义：`active` 活动进行中；`exception` 异常待核对；`ready` 正常待认定；`submitted` 待带队核实；`returned` 退回待补充；`verified` 待学院审核；`approved` 已认定；`rejected` 不予认定（可查看原因并再次提交申请）。

### 5.5 认定（decisions）与更正

- 仅审核人，且记录属于本院；`items:[{id,version}]`（兼容 `record_id`/`expected_version` 别名）。
- 批量认定（`len(items)>1` 且 `approve`）**只允许 `ready` 记录**；混入异常/已核实/任何非正常件 → `409 BATCH_EXCEPTION`（附 `conflicts:[{id,status}]`），整批不写。单条 `approve` 允许 `ready` 或 `verified`。
- `approve` 前提：任务已确认完成（`done`）、区间有效且分钟 > 0、不与本人其他有效记录重叠；否则 `EXCEPTION_NOT_READY` / `OVERLAP_CONFLICT`。时间来源：`ready` 用扫码区间（`scan`），`verified` 用核实区间（`verified`，核实区间优先）。
- `reject`：必须填理由；可处理 `ready/exception/verified/returned`；`submitted`（待带队核实）不可直接拒绝（`409 INVALID_STATE`，可退回或等核实）；若记录此前已有生效的通过决定（即更正/异议申请被驳回），则保留原有效决定与分钟、状态回到 `approved`、在途单 `REJECTED`，并追加一条 `reject` 决定与历史。
- 决定表 `decisions` 只追加，按 `(record_id, revision)` 唯一；`records.current_decision_id` 指向当前生效决定；旧版本永远可查。
- 预览 `POST /decisions/preview` 与确认执行**同一套校验与计算**但不写库；返回：
  `{ok:true, preview:true, action, before, after, rule_version, students:[{student_id,before_minutes,after_minutes,before_credit,after_credit,before_credit_hundredths,after_credit_hundredths,remaining_before,remaining_after,version}], items:[{id,student_id,activity_id,student_name,apply,before_minutes,after_minutes,before_status,after_status,start_at,end_at,source,student_before_minutes,student_after_minutes,student_before_credit,student_after_credit,remaining_minutes}]}`
  - 顶层 `before`/`after` 为涉及学生的学期有效分钟合计（单人即该生变更前后分钟，如 480→465）。
- 确认 `POST /decisions` 返回 `{ok:true, action, before, after, rule_version, items:[{id,status,minutes,version,decision_id,revision,apply}], students:[学分行...], decision_ids:[...]}`；任一行版本过期返回 `409 STALE_VERSION`（附 `conflicts:[{id,version,current_version}]`）。
- 版本过期、越权或状态不符时整批回滚；并发更正/批审/授分通过 `students_term` 行锁（按 student_id 升序）与 `records` 行锁（按 id 升序）串行化，旧表单必然得到 `STALE_VERSION` 或同键旧回执。

### 5.6 学分状态机（单学期最多 0.50 学分 = `credit_hundredths: 50`）

```
below(valid minutes < 480) ⇄ eligible(≥ 480, 达标待认定)
eligible --grant(审核人)--> granted
granted --依据记录被更正/替换--> pending(待复核，有效学分暂计 0，保留原决定与依据)
pending --grant(复核达标且无阻断)--> granted         pending --revoke(审核人, 理由)--> revoked
granted --revoke(审核人, 理由)--> revoked           revoked --grant(≥480 且无阻断)--> granted
```
- `POST /credits {student_id, version, action:"grant"|"revoke", reason}`：
  - `version` 与学生当前 `version` 不一致 → `409 STALE_VERSION`（附 `current_version`）。
  - `grant`：`minutes < 480` → `409 NOT_ELIGIBLE`（附 `minutes,target_minutes,remaining_minutes`）；存在任何 `exception/submitted/returned/verified` 记录 → `409 CREDIT_BLOCKED`（附 `blocking_records:[{id,status}]`，先逐条处理）；状态为 `granted` 时幂等返回同一结果（`already:true`，不新增决定）；否则写入 `credit_decisions`（append-only，记录 `basis_decision_ids` 全部当前有效通过决定、规则版本、处理人、理由）并置 `granted/50`。
  - `revoke`：须填理由；仅 `granted` 或 `pending` 可撤销；写入撤销决定并置 `revoked/0`。
- 授分后若其依据记录被新决定替换 → 自动转 `pending`（有效学分 0）；仅当新增的是无争议分钟且原依据未变时保持 `granted`。`pending` 时只有审核人显式 `grant`（复核达标）或 `revoke` 才能改变状态。
- 学分变更历史保存在 `credit_decisions`（`revision` 递增）；`GET /state` 的 `Student.credit/version` 即时反映。

### 5.7 现场核验方式、动态二维码与考勤

- **两种方式严格分离**：`activities.attendance_mode` ∈ `code`（6 位现场码，默认）| `qr`（动态二维码）。`POST /rounds` 按方式只下发一种凭证（见 §4 表）；`POST /attendance` 校验 `method` 与方式匹配：`qr` 必须 `scan` 且 `code` 为 `ljt|qr|2|<活动>|<in/out>|<轮次>|<令牌>`，`code` 必须 `manual` 且 `code` 为 6 位数字；不匹配返回 `409 METHOD_MISMATCH`。`code_rounds` 记录 `method` 与 `qr_token`。
- **轮次与令牌**：`code` 模式每轮生成 6 位数字（`LJT_CODE_TTL_SECONDS`，默认 60 秒）；`qr` 模式每轮生成 24 字节 `crypto/rand` 的 base64url 令牌（`LJT_QR_TTL_SECONDS`，默认 15 秒），同一轮内重复取码复用同一令牌与到期时间。新轮次、切换阶段（`switch_out`）、结束、切换核验方式均立即作废旧轮次（Redis 当前轮次键删除 + `code_rounds.invalidated_at`）。
- **校验顺序**：角色 → 阶段（`in` 才能签到、`out` 才能签退，否则 `PHASE_CHANGED`/`INVALID_STATE`）→ 方式匹配（`METHOD_MISMATCH`）→ 失败锁定（同一学生同场连续失败达 `LJT_CODE_MAX_FAILURES` 默认 5 次 → `429 TOO_MANY_REQUESTS`，`retry_after` 秒，`LJT_CODE_LOCK_SECONDS` 默认 60）→ 当前轮次/令牌校验 → 有效报名（`NOT_ENROLLED`）→ 重复同阶段返回原回执（`already:true`）→ 签退必须有签到（`OUT_WITHOUT_IN`）→ 定位/设备防作弊 → 写入 `attendance_events`。
  - `code` 模式：错码计一次失败并返回 `422 CODE_INVALID`；已过期的旧轮次码同样 `CODE_INVALID`。
  - `qr` 模式：当前轮令牌必须与 Redis/DB 当前轮一致；**仍是历史有效轮次（旧轮次）的令牌** → `422 EXPIRED_CODE`（提示刷新，不计失败）；格式错、活动不符、阶段不符、伪造令牌或非当前/非历史有效令牌 → `422 QR_INVALID`（计一次失败）。响应不回显凭证内容；`method` 记录 `scan`/`manual`。
- **现场设置与审计**：发布者（`host` 所有者）在 `published`/`in`/`out` 期间可通过 `PATCH /activities/:id` 调整 `attendance_mode`、场地中心 `geo_lat/geo_lng`、`geo_radius_m`（30–500 米）与 `notes`；切换方式立即 `stopCodes`；改动写 `audit_logs`（`action='activity_field_settings'`）。`closed`/`cancelled` 不可修改。网页端入口：现场名单抽屉「现场设置」居中卡片（方式单选 + 高德地图选点 + 半径快捷值 + 快捷中心），保存即生效；发布后履约字段（标题/校区/地点/任务/完成标准/名额/时间）保持 `409 FIELD_LOCKED`。
- **存储**：PostgreSQL `code_rounds`（`method`/`code`/`qr_token`/`invalidated_at`）+ Redis 当前轮次键（`{prefix}round:{activity_id}:{kind}`，JSON 含 `mode`/`qr_token`）。校验同时检查 Redis 当前轮次与数据库有效性/阶段/方式，因此 **Redis 丢键、回滚或残留旧键都不会让过期码/旧码复活**。
- **地图（代理边界）**：`/maps/config` 只下发 `LJT_AMAP_JS_KEY` 与 `service_host:"/api/v1/_AMapService"`；JS API 2.0 的 REST 请求经 `_AMapService` 代理注入 `LJT_AMAP_SECURITY_CODE`；`/maps/search`、`/maps/regeo` 由服务端注入 `LJT_AMAP_WEB_KEY`（超时 8 秒、响应 2 MB、过滤无效 POI，错误不回显 Key/上游原文）。底图/POI 为 GCJ-02，入库/围栏/考勤为 WGS84；`web/src/amapGeo.js` 只在选点/展示边界换算。
- **定位与防作弊（服务端唯一判定）**：
  - 设备标识：请求头 `X-Device-Id` 须为 8–64 位 `[A-Za-z0-9_-]`，否则 `422 DEVICE_REQUIRED`；服务端只存 `sha256("ljt-device-v1|"+id)` 摘要，不存原文、不回显。同活动内该摘要已被其他学生成功考勤使用 → `409 DEVICE_SHARED`（不写事件，记 `device_shared`）。
  - 坐标：缺少 `lat/lng/accuracy` → `422 GEO_REQUIRED`；`lat/lng` 非有限或越界 → `422 GEO_INVALID`。
  - 精度：`1 ≤ accuracy ≤ 80` 米，否则 `422 GEO_ACCURACY_LOW`（`field:"accuracy"`，含 `accuracy_m/min_accuracy_m/max_accuracy_m`）。
  - 围栏：`d = Haversine(lat,lng,geo_lat,geo_lng)`（WGS84，R=6371000m）；`tol = min(accuracy/2, 20, radius/2)`；`d ≤ radius + tol` 通过，否则 `422 GEO_OUT_OF_RANGE`（`field:"lat"`，含 `distance_m/radius_m/tolerance_m/allowed_m/accuracy_m`）。
  - 瞬移：同一学生上一条成功定位与本次 >1000 米且隐含速度 >300 km/h → `422 GEO_TELEPORT`（含 `jump_distance_m/elapsed_seconds/speed_kmh`，记 `geo_jump`）。
  - 任何不通过均不写 `attendance_events`、不写处理历史；`geo_rejections` 表通过独立连接写入（不随失败事务回滚）。连续 8 次拦截 → Redis `geolock:` 暂停 60 秒返回 `429 TOO_MANY_REQUESTS`。成功事件落库 `lat/lng/accuracy_m/distance_m/geo_status='ok'/device_id(摘要)`；学生端活动 JSON 不含精确坐标，记录 JSON 仅返回距离/精度/状态与最近拦截记录。
- Redis 不可用：`POST /rounds` 与 `POST /attendance` 返回 `503 CODE_SERVICE_UNAVAILABLE`，不写任何事件；恢复后可重新开码。

### 5.8 统计与导出（仅学院审核人，仅本院）

- `GET /reports/terms?class_name=`：以学院名册为底（含从未报名者与空班），每人取 `students_term` 当前有效分钟与学分状态。列：
  `导出批次, 导出时间, 演示标志, 学期, 规则版本, 学院, 班级, 应统计人数, 已达标人数(有效分钟≥480), 已授分人数(granted), 待复核人数(pending), 有效分钟合计, 达标率(已达标/应统计；空班为 —)`。
- `GET /reports/activities?activity_id=&class_name=`：每份记录当前版本一行（含未认定/异常/进行中记录，未认定有效分钟为 0，不计待审建议）。列：
  `导出批次, 导出时间, 演示标志, 学期, 规则版本, 学院, 活动编号, 活动名称, 活动状态, 班级, 学生模拟编号, 记录编号, 当前版本, 修订号, 完成情况, 时间来源(现场码/现场扫码/现场码签到、扫码签退/扫码签到、现场码签退/人工核实/无), 生效起点, 生效终点, 有效分钟, 记录状态, 状态码, 审核决定, 决定编号`。时间来源按签到与签退两条原始考勤事件分别取值：两阶段相同写单一方式，不同则并列；人工核实写 `人工核实`，无打卡写 `无`。
  明细只含模拟编号，不含申请全文、情况说明、依据文本等凭据。
- CSV：`text/csv; charset=utf-8` + UTF-8 BOM + CRLF，可被 Excel/WPS 正确打开；以 `= + - @ Tab CR` 开头的文本单元格前置 `'` 防止被当作公式执行（界面/JSON 数据不受影响）。
- 响应头：`Content-Disposition: attachment; filename="laojitong_terms_*.csv"`、`X-Export-Batch`、`X-Export-Rows`；每行带同一导出批次、导出时间、`模拟数据（DEMO）`、学期、`DEMO-1`。
- 每次导出写入 `audit_logs`（操作人、类型、筛选项、格式、行数、批次、时间）。
- 统计在同一 `REPEATABLE READ READ ONLY` 事务快照内计算：同一快照下“学期汇总有效分钟合计 = 学生个人有效分钟之和 = 同范围活动明细当前版本有效分钟之和”。`format=json` 返回同样口径的结构化数据（`{ok,export_batch,exported_at,demo,term,rule_version,filters,rows,total}`）。

### 5.9 权限与隔离矩阵

| 能力 | student | host | audit |
|---|---|---|---|
| 查看活动 | 本院非草稿（含已结束/已撤销） | 仅自己名下（含草稿） | 本院非草稿 |
| 查看记录/学生 | 仅自己的记录与本人学生行 | 仅自己活动的记录；仅自己活动有效报名涉及的学生 | 本院全部记录与名册（含零记录） |
| 创建/修改/动作/动态码/完成确认 | ✗ 403 | 仅本人活动（他人活动 404） | ✗ 403 |
| 报名/退出/考勤/提交核对 | 仅本人 | ✗ 403 | ✗ 403 |
| 退回核对单 | 仅提交/补充本人记录 | 仅本人活动的 `SUBMITTED` | 本院 `SUBMITTED`/`VERIFIED` |
| 核实例外/更正 | ✗ 403 | 仅本人活动 | ✗ 403 |
| 认定/预览/授分/撤销学分/导出 | ✗ 403 | ✗ 403 | 仅本院（跨院记录 404 / 数据不可见） |
| 跨院学生访问本院活动 | 404 NOT_FOUND | — | — |

可见性由服务端在列表、详情、导出与所有写接口统一判定；越权对象一律按“不存在”处理或返回 403，不泄露数据。

## 6. 数据模型与存储

PostgreSQL 表（`internal/app/db.go` 内嵌 DDL，启动自动执行）：

`terms, colleges, classes, users, students_term, activities, enrollments, records, attendance_events, geo_rejections, code_rounds, cases, case_events, record_history, decisions, credit_decisions, audit_logs, request_keys, sessions`

- 定位与核验方式列（`ensureSchema` 对旧库执行幂等 `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`）：`activities.attendance_mode`（`code`/`qr`，默认 `code`）、`activities.geo_lat, geo_lng, geo_radius_m`；`code_rounds.method, qr_token`；`attendance_events.lat, lng, accuracy_m, distance_m, geo_status, device_id`；`geo_rejections(activity_id, student_id, record_id, kind, at, result, distance_m, accuracy_m, radius_m, device_id, request_id)`（追加式拦截记录，无外键）。
- 已有旧演示库若未重置，旧活动 `geo_lat/geo_lng` 为空，考勤会返回 `409 GEO_NOT_CONFIGURED`；升级后请执行 `deploy/reset-demo.ps1 -Yes` 重置，或由带队人新建带围栏活动。

- `enrollments(activity_id, student_id)` 唯一；`records.enrollment_id` 唯一；`attendance_events(enrollment_id, kind)` 唯一；`cases` 在途部分唯一索引；`decisions(record_id, revision)` 唯一；`credit_decisions(term_id, student_id, revision)` 唯一。
- 关键索引：活动(学院, 开始时间)、活动(负责人, 状态)、报名(学生, 状态)、报名(活动, 状态)、记录(活动, 状态)、记录(学生, 学期)、记录(状态)。

Redis 键（前缀 `LJT_REDIS_PREFIX`，默认 `ljt:`）：

| 键 | 值 | TTL |
|---|---|---|
| `round:{activity_id}:{in\|out}` | JSON `{round_id, code, expires_at, mode, qr_token}`（`code` 模式 `qr_token` 为空；`qr` 模式 `code` 为空） | `LJT_CODE_TTL_SECONDS`（code）/ `LJT_QR_TTL_SECONDS`（qr） |
| `fail:{activity_id}:{student_id}` | 连续错码计数 | 10 分钟 |
| `lock:{activity_id}:{student_id}` | `1`（暂停标记） | `LJT_CODE_LOCK_SECONDS` |

Redis 中不保存动态码以外的业务数据；清空 Redis 只影响当前动态码与错码计数，不丢失任何考勤、认定或学分数据。

## 7. 自动化测试

```powershell
# 全部测试（纯逻辑单测 + 真实 PG/Redis 集成测试）
go test ./... -count=1
# 仅纯逻辑单测（不需要数据库/Redis）
go test ./internal/app -run "TestEffectiveMinutesClipping|TestIntervalOverlapBoundary|TestParseAndFormatTime|TestTermIDFor|TestCSVSafe" -count=1 -v
```

集成测试使用独立的测试库与 Redis 库，不影响开发数据：

- 数据库：`LJT_TEST_DATABASE_URL`，默认 `postgres://laoji:laoji_local@127.0.0.1:55432/laoji_test?sslmode=disable`（不存在时自动 `CREATE DATABASE laoji_test`；每个用例开始前 `DROP SCHEMA public CASCADE` 并重新建表、写入种子）。
- Redis：`LJT_REDIS_ADDR`（默认 `127.0.0.1:56379`）的 **db 1**，键前缀 `ljt-test:`，每个用例开始前清理。
- PostgreSQL 或 Redis 不可达时，集成测试会 `Skip`（不会误报失败）。

| 测试函数 | 覆盖内容（对应 ACCEPTANCE 编号） |
|---|---|
| `TestEffectiveMinutesClipping` / `TestIntervalOverlapBoundary` / `TestParseAndFormatTime` | T12 时间裁剪（120/104/80/逆序/零时长/提前结束）、T13 重叠与首尾相接边界、时间解析 |
| `TestHealthAndAuth` | 健康检查、401/账号密码错误、四角色登录、规则信息 |
| `TestSeedStateByRole` | 三角色 state 范围、六场样本活动 + 一场正在签到、组 C 分布、已撤销/草稿/历史学期/跨院隔离、空班与零记录（T01/T21/T23） |
| `TestActivityLifecycleAndValidation` | T02 发布必填与字段定位、草稿保留、发布锁定、PATCH 版本、撤销释放名额与原因回读、越权 404 |
| `TestEnrollmentRulesAndIdempotency` | T03 重复报名/同键回执、T05 冲突与相邻边界、T06 退出幂等/重报/满员/截止（含 `FULL/TIME_CONFLICT/DEADLINE_PASSED`） |
| `TestConcurrentLastSeat` | T04 38 个学生并发抢 1 席：仅 1 人成功、37 人 `FULL`、名单/计数/记录一致 |
| `TestConcurrentOverlappingEnrollment` | T05 并发报两个相交场次只通过一场；首尾相接允许 |
| `TestAttendanceLiveAndLockout` | T07 正常签到/签退/重复回执；T08 连续 5 次错码锁定 60 秒、拒绝时无事件；T09 阶段/错场/逆序/未报拒绝、换阶段旧码作废；结场停码；任务完成确认与异常隔离；T17 不予认定须理由、驳回后再申请与主动核实 |
| `TestAutoCloseAndUnstartedClose` | T11 超窗自动结场幂等、手动结束并发只结一次、未开场逾期关闭不判缺勤、关闭后不占冲突 |
| `TestMissingCheckoutCaseToCreditAndCorrection` | T15 漏签退原例 375→480、105 分钟人工核实、原签退仍缺失、授分前有效学分 0；T16 双击申请/退回/补充复用单号与事件；T19 授分后更正 480→465、三处一致（学生/审核/导出）、学分 `granted→pending→revoked`、旧决定可查、预览不写库 |
| `TestBatchDecisionsAndReports` | T14 混批整体拒绝、正常 27 人 3240 分钟、异常 3 条隔离、授分 0；T18 跨门槛与判定；T20 版本过期整批不写并指认冲突行；T21 名册/空班/跨学期；T22 导出口径一致、UTF-8 BOM、公式注入转义、导出日志、权限（T23） |
| `TestCreditRulesAndConcurrency` | T18 未达标/未处理异常阻断授分、复核确认、单学期仅 0.50；T20 并发授分仅一次成功、更正与授分并发绝不留下基于过期分钟的有效学分 |
| `TestOverlapConflict` | T13 区间重叠拦截与修正后重新认定 |
| `TestRedisDegradedAndCodeInvalidation` | T24 Redis 不可用时停发新码/考勤 503/读接口可用；恢复后重新开码；丢键/残留旧键时旧码不复活；同键重放与单阶段单事件 |
| `TestGeoMathAndFence` | 定位纯逻辑：Haversine/偏移、半径 30/150 米与精度 1–80 米边界、容差 `min(acc/2,20,R/2)`、容差内通过/外拒绝、非法坐标/NaN、围栏外/低精度文案、设备标识格式、瞬移阈值（>1km 且 >300km/h）、种子定位证据确定性与围栏内（T31/T32/T33/T34） |
| `TestActivityGeoValidationAndSeed` | 活动定位发布必填/范围校验、草稿可缺省、发布回读与坐标锁定（FIELD_LOCKED）、学生端隐藏精确坐标、种子非草稿活动围栏完整、组 C 第 29 人拦截记录（642.5 米）、学生乙缺签退 `geo_in` 有证据而 `geo_out=null`（T31/T35） |
| `TestGeoFenceAndAntiCheat` | 缺定位/精度异常/精度不足/围栏外/缺设备/非法设备标识均 422 且零考勤写入并留拦截记录；错误短码仍优先 CODE_INVALID 且不记围栏日志；容差边界 154 米通过、160 米拒绝；设备摘要落库且不存原文；同设备多账号 `DEVICE_SHARED`；换本人设备成功；签到/签退双定位；连续 8 次拦截后 429 锁 60 秒；记录 JSON 不含原始坐标（T32/T33/T34/T35） |
| `TestGeoTeleport` | 同一学生相邻两场相距约 8 公里，第一场签到成功后立即在第二场签到 → `422 GEO_TELEPORT`、不写事件、记录 `geo_jump` 拦截（T34） |
| `TestStudentFieldLeader` | 学生带队授权：指定本场带队学生可查看现场、发布者撤回后立即失效，不能同时报名自己带队场次（T37 前置/权限） |
| `TestAMapServiceProxyInjectsJSCode` | `/v3/log/init` 代理注入 `jscode`、覆盖客户端传入 `jscode`、`/v4/map/styles` 走 `webapi.amap.com`、拒绝 POST 与非法路径、缺安全密钥 503（T31） |
| `TestAttendanceModesSeparateAndQRCodeAntiReplay` | 现场码/动态二维码双模式严格分离（QR 只返 `qr_payload`、手动输码 `METHOD_MISMATCH`）、伪造/异场 `QR_INVALID`、旧轮次有效令牌 `EXPIRED_CODE` 不罚、DB 过期后旧码失效、发布者进行中切 code 停旧码、调整半径 260→300 立即生效并回执、title 仍 `FIELD_LOCKED`、审计 `activity_field_settings`、关闭后 `INVALID_STATE`（T37/T38） |

`go vet ./...` 无告警；当前共 **28** 个测试函数全部通过（`go test ./internal/app -count=1 -v`，2026-12-24 实测 `ok laojitong/internal/app 9.420s`）。测试运行环境实测：Go 1.27.5、PostgreSQL 17.12、Redis 8.12.2（Windows）。

## 8. 契约之外的兼容性约定（联调备忘）

- `POST /rounds` 与 `POST /activities/:id/actions` 等请求体可传 `{}` 或省略（`POST /rounds` 无字段）；`POST /sessions` 请求体为 `{account,password}`。
- `POST /decisions` 的 `items` 同时接受 `{id,version}`（契约）与 `{record_id,expected_version}`（PLAN 样例别名）。
- `POST /decisions/preview` 的 `action:"reject"` 允许 `reason` 为空（仅预演；正式提交不予认定必须填理由）。
- `completion` 的 `note`：`done:false` 时必填（未完成须逐项注明原因）；`done:true` 时可选。
- 审核人可将 `verified` 记录退回补充，带队人重新核实时仍使用 `POST /records/:id/case {action:"verify", ...}`；带队人也可对 `approved` 记录直接 `verify` 发起更正复核。
- 活动草稿在 `state.activities` 中仅对负责人返回，字段允许为空（`start_at/end_at/deadline/closed_at` 为 `null`，`capacity` 可为 0）。
- 所有响应带 `X-Request-Id`（也是错误体的 `request_id`）；如前端自带 `X-Request-Id` 会沿用（≤64 字符）。
- 后台自动结场存在最长约 15 秒延迟，但任何 `GET /state`、报名、考勤、动作或读操作都会立即触发同一幂等结场，所以前端看到的永远是结场后的状态。

## 9. 已知限制（与 PRD 范围一致）

- 仅支持单学期演示数据、单学院范围、Asia/Shanghai 时区、同日场次；不接学校教务、不提供真实微信登录/订阅消息。
- 不做候补、课表导入、附件上传、人脸考勤、持续定位/轨迹、公开排名、积分商城、AI 自动评定；**签到/签退瞬间的定位围栏校验与防作弊已实现**（见 §5.7）。
- 定位与防作弊的能力边界：仅 WGS84、无第三方地图 SDK/KEY；场地坐标为演示近似值（两校区中心参考 OpenStreetMap，© OpenStreetMap contributors，ODbL），不是校园测绘数据。微信 `getLocation` 需真实 AppID/类目/隐私指引，真机定位、虚拟定位对抗与真实弱网尚未验证；详见 `research/geo-anticheat.md`。
- 设备标识为客户端本地生成的软绑定（服务端只存摘要），清缓存/重装/换机后会变化；不采集硬件标识；定位/设备结论仅是辅助证据，最终依赖带队人核实与学院审核。
- 密码为固定演示口令 `demo123`，数据全部虚构；`DEMO-1` 规则数值仅为演示跨阈值变化，不代表学校真实规定。
- 自动补现场场次（`EnsureLiveSample`）只在启动时执行；长期运行后种子现场场次会正常超窗结场（此时可重启服务获取新现场场次，或由带队人按正常流程新建短场次）。
- 未做 HTTP 限流/防重放以外的安全加固（比赛演示用途）；令牌 256 位随机、会话 7 天过期、密码 bcrypt 存储。
