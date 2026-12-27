# 劳纪通比赛版联调协议
本文件是 PRD / PLAN 的实现契约。/api/v1 前缀，Bearer token，时间 ISO8601 带时区，ID 字符串。无外层 data。错误 HTTP 4xx/5xx {code,message} 中文。空数组 []。业务写入带 Idempotency-Key。默认使用校历覆盖当天的学期，往期记录只读。
POST /sessions {account,password} 返回 {token,user}。本地演示 admin / stu1 / stu2，统一密码 demo123。管理员使用一个管理端，学生带队无需更换账号。
DELETE /sessions/current 撤销当前会话，返回 {ok:true}。原凭据再次请求受保护接口返回 401。
GET /auth/meta 返回 registration_colleges，每个学院包含 name 和 majors，每个专业包含 name 和 short。班级显示名由专业简称、两位入学年份和班号组成，如软工253、数据251。班级身份以 class_id 为准。报表 class_name 筛选兼容原始班名和显示名。
POST /auth/register 正式模式须提供 student_no、name、password 和 activation_code。学院、专业、班级取自学籍表 student_registry。演示模式自助注册的 college_name、major 须匹配同一学院的专业目录。排名区分演示账号和自注册账号。
POST /uploads/evidence 仅学生上传证明照片，multipart 字段 file，支持 JPG、PNG 和 WebP，最大 5 MB。提交申请时只接受本人已上传的照片。
GET /uploads/evidence/:name 需要登录。本人可查看，照片关联申请后，相应学院审核人或该活动的 host 可查看。无权访问返回 404，成功响应使用 private, no-store。
GET /state 可选 term_id。学生仅查看自己的记录和报名。定向活动向符合发布范围的学生、在任带队人和本场 pending 或 active 学生显示。演示学生可查看本院、校级及本人带队的活动。校级管理员的 user.school_admin=true，可管理全校活动及名册，新建活动由莆田学院发布。学院管理员管理本院活动，host 仅管理本人活动。往期核实与认定写入返回 409 TERM_ARCHIVED。格式
```
{user,server_time,activities:Activity[],records:Record[],students:Student[]}
User {id,name,role:"admin"|"host"|"audit"|"student",class_name}
Student {id,name,class_name,minutes,credit:"below"|"eligible"|"granted"|"pending"|"revoked",version}
Activity {id,title,campus,place,task,standard,notes,capacity,start_at,end_at,signup_start,signup_open_at?,deadline,status:"draft"|"published"|"in"|"out"|"closed"|"cancelled",count,joined:boolean,version,reason,closed_at,geo_radius_m,attendance_mode:"code"|"qr",fences:Fence[],enrollment_state:"pending"|"active"|"rejected"|"left"|"expired"|"cancelled"|null,enrollment_action:"apply"|"withdraw"|"cancel"|"approve"|"import"|"reject"|"expire"|"release"|null,enrollment_version:number|null,pending_count?:number}
  GET /state 对缺少 signup_start 的旧活动可额外返回 signup_open_at（ISO8601）。仅用于展示首次发布的时间。无发布日志的直接生成演示活动使用创建时间，时间与报名记录或截止时间矛盾时省略。报名校验仍以 signup_start 为准。
  Fence 管理端/非学生视角 {id,name,lat,lng,radius_m}（按提交顺序/ sort_order 排列）；学生端（含被指派带队学生）仅返回公开的 {id,name,radius_m}，绝不下发精确坐标。`fences` 始终为数组：未配置围栏的草稿为 []；存量单点（无 activity_fences 行但 geo_lat/geo_lng 非空）读模型无损合成为恰好一处（id=F-<活动id>-01，名称取 place，空则“活动场地”）。`geo_radius_m` 保留兼容，恒等于首围栏半径；非学生视角的 `geo_lat/geo_lng` 恒等于首围栏中心（学生端不返回）。
  管理端额外可见精确场地坐标 geo_lat,geo_lng（学生端不返回）；草稿未填时 geo_lat/geo_lng 为 null、fences 为 []。
  start_at/end_at/signup_start/deadline 均为带时区的 ISO8601（按北京时间展示与回读，精确到秒），三个发布入口与 GET /state 回显一致。存量已发布活动缺少 signup_start 时回显 null，按“发布即开放”兼容：不回填虚假历史时间，也绝不把 deadline 当作 signup_start。joined 仅当查看者本人 enrollment_state=active 时为 true；pending/rejected/left/expired/cancelled 与未报名均为 false。count 始终只统计 state='active' 的正式报名；pending 不占名额、不计入 count。
  学生查看者在每场活动读取本人 enrollment_state、enrollment_action（区分 apply 提交 / withdraw 已撤回待审申请 / cancel 历史取消 / approve 已通过 / import 已导入 / reject 未通过 / expire 活动已失效 / release 活动撤销或关闭；历史行 last_action='' 返回 null）与 enrollment_version（本人报名行乐观版本，无报名行或非学生为 null）。旧 active 报名行（last_action=''）保持有效，无需补审。带队人与管理员（含原发布者 host）对可管理/带队活动额外读取 pending_count（仅计 state='pending'）；其他学生不返回该字段。
  报名状态口径：
  | state | 申请人展示 | 占名额 | 本场正式劳动记录 | 现场考勤 |
  |---|---|---|---|---|
  | 无行 | 未开放 / 可报名 / 已截止 | 否 | 无 | 否 |
  | pending | 待带队人审核（last_action=apply） | 否 | 无 | 否（即使拿到现场码也返回 403 NOT_ENROLLED） |
  | active | 已报名（last_action=approve 或 import，旧行为空） | 是 | 恰好 1 条（status=active, completion=pending） | 进入阶段且通过核验后允许 |
  | rejected | 未通过（last_action=reject） | 否 | 无 | 否 |
  | left | 已撤回（withdraw）或已取消报名（cancel） | 否 | 历史退出无记录 | 否 |
  | expired | 已失效（开场后剩余申请或到期未开场；last_action=expire） | 否 | 无 | 否 |
  | cancelled | 活动已撤销 / 未开展关闭 / 提前结场结束待审（last_action=release） | 否 | 不建新记录；正式记录按撤销/结场原规则处理 | 否 |
  pending/rejected/expired/cancelled/left 不计入正式人数、名单、学分、考勤资格与导出人次。
Record 每个有效报名一条 {id,activity_id,student_id,name,class_name,in_at,out_at,completion:"pending"|"done"|"fail",completion_note,status:"active"|"exception"|"ready"|"submitted"|"returned"|"verified"|"approved"|"rejected",suggested:number,minutes:number,version,case_note,proposed_start,proposed_end,verified_start,verified_end,evidence,reason,history:[{at,actor,action,note}],geo_in,geo_out,geo_radius_m,geo_rejections,geo_rejection_count}
  geo_in/geo_out：无对应考勤事件为 null；有事件时为 {status:"ok"|"unrecorded",distance_m,accuracy_m,radius_m,fence_id,fence_name?}（不含原始经纬度）。新事件使用发生当时的命中围栏快照：radius_m 为该围栏半径、fence_id/fence_name 为命中地点，不随活动之后调整围栏而改变。旧事件缺快照时 radius_m 回退活动当前半径口径（兼容），fence_id 为空串且不返回 fence_name，不伪造名称。
  geo_rejections：最近至多 5 条被拦截的定位/设备校验尝试 [{at,kind:"in"|"out",result,distance_m?,accuracy_m?,radius_m?,fence_id?,fence_name?}]；result ∈ out_of_range|low_accuracy|missing_geo|invalid_geo|device_missing|device_shared|geo_jump；radius_m/fence_id/fence_name 为所选解释围栏的快照（旧记录或缺少选择时省略/为空，不伪造），失败尝试不保存原始经纬度；geo_rejection_count 为总次数。
  Record 顶层 `geo_radius_m` 保留兼容（活动当前首围栏半径），与 geo_in/geo_out 的事件快照 radius_m 相互独立。
```
所有写入成功返回 {ok:true} 或至少包含 id 的对象，前端重新拉 state。提交时间使用 ISO 字符串，缺失为 null 或空串。
PUT /activities/:id/leader {accounts:string[],version:number} 保存完整带队名单，空数组撤回全部。只允许管理本场的管理员或兼容的原发布者操作，支持 published/in/out；draft/closed/cancelled 返回 409 INVALID_STATE。旧版单账号请求 {account,version} 仍兼容，但本场名单已有 ≥2 名带队人时返回 409 MULTIPLE_LEADERS，不能借旧请求覆盖或清空多人名单。
  名单去重，只允许管理名册内 role=student 的账号。全校管理员可选全校学生，按 student_no 搜索，提交 account（含范围外学生、管理员、不存在或空账号时整批 422 VALIDATION_ERROR，field=accounts 并在 message 指明无效账号，不部分覆盖）；version 须等于当前版本（409 STALE_VERSION）；整批名单校验冲突：本人本场待审/已通过报名、同期已带队、同期已通过报名其他活动均返回 409 TIME_CONFLICT（message 与 conflict 对象指明学生与冲突活动），同一学生不能既是参与者又是带队人；相邻时段不冲突，其他活动待审申请不占用名额。带待审申请时不允许移除到 0 名带队人（409 LEADER_REQUIRED，message 含“待审”，extra.pending_count 为待审数）；替换为其他 ≥1 名带队人在单事务内原子生效，原待审申请保留且新带队人可立即审批。撤权立即生效并作废旧现场码与旧二维码轮次（stopCodes），写审计 activity_leader（detail 含 from/to/added/removed）。
GET /state 管理员的 students 增加 account，管理活动的用户可见 leaders:[{id,name,account}]。学生仅见每场自己的 leading 布尔值、enrollment_state/enrollment_action/enrollment_version；带队场次不生成本人劳动记录。进行中可见 arrived/departed 汇总，可调用本场 rounds 和 actions 的 open、switch_out；可管理或带队者（含原发布者 host）可见每场 pending_count（仅统计 pending），count 仅统计 active。

POST /activities {title,campus,place,task,standard,notes,capacity,start_at,end_at,signup_start,deadline,leader_accounts:string[],publish:boolean,fences:[{id?,name,lat,lng,radius_m}],geo_lat,geo_lng,geo_radius_m,attendance_mode}，PATCH /activities/:id 同上 + version
  发布校验（POST publish=true、PATCH 草稿 publish=true、POST /activities/:id/actions publish 三条路径共用）：
  - 四个时间点齐全且 signup_start < deadline <= start_at < end_at；活动开始与结束须为同一自然日且在本学期内；deadline 须晚于服务器当前时间；新发布至少 1 名带队人、至少 1 处有效围栏。草稿允许缺项（围栏可为 0 处），但已填时间/名单身份/围栏项须合法完整；草稿保存不查带队时段冲突，发布时按最终名单重新校验整份名单。
  - 围栏 fences 按提交数组顺序保存（sort_order=索引），create/patch 在同一事务内整批原子替换（失败整笔回滚，不部分覆盖）。每项校验：name trim 后 1–30 字必填；lat∈[-90,90]、lng∈[-180,180]，不可 (0,0)；radius_m∈[30,500] 的整数；名称（忽略大小写）重复定位到后出现项的 fences[i].name、中心坐标（约 0.1 毫米内视为同点）重复定位到后出现项的 fences[i].lat，并给出中文重复提示。错误字段精确到 fences[i].name / fences[i].lat / fences[i].lng / fences[i].radius_m（如 fences[1].name）；发布 0 处或 fences 缺失/为 null 且未按旧 geo_* 提供时定位到 fences 或沿用旧字段 geo_lat。id 可选：仅当回传本活动已有围栏 id 且同批未重复时沿用，否则服务端生成新 id（保证唯一稳定；编辑顺序调整/改名/改半径/移动不换 id）。
  - 旧 geo_lat/geo_lng/geo_radius_m 入参兼容：仅当未传 fences（或 fences 未显式给出）且显式改动 geo_* 时按单围栏处理（现有活动沿用首围栏 id/名称，新建取 place/空则“活动场地”；仅改半径保留原中心/名称；显式 null 清空经纬度在草稿中等价 0 处）。未传 fences 且 geo_* 未改动时绝不改动已有围栏——只改备注或切换 attendance_mode 不会把多处压成单点；旧客户端回传与当前首围栏等值的 geo_* 也不视为改动。同时传 fences 与 geo_* 时以 fences 为准，geo_* 由首围栏同步派生。旧字段校验保持：geo_lat∈[-90,90]、geo_lng∈[-180,180]（发布不可 0,0）、geo_radius_m∈[30,500]（默认 150），草稿经纬度须成对填写；旧错误字段仍为 geo_lat/geo_lng/geo_radius_m。
  - 草稿编辑（PATCH 草稿）：未传字段保持原值；显式 null（start_at/end_at/signup_start/deadline/leader_accounts/fences 等）或空数组/空串清空；fences:[] 或 null 清空为 0 处并同步清空 activities.geo_lat/geo_lng。草稿重新打开回显时间、名单、全部围栏及核验方式；草稿发布失败保留草稿状态、版本、字段、名单与围栏不变。
  - 校验失败 422 VALIDATION_ERROR，field 精确指向首个错误字段：title/campus/place/capacity/leader_accounts/start_at/end_at/signup_start/deadline/task/standard/attendance_mode/fences/fences[i].name/fences[i].lat/fences[i].lng/fences[i].radius_m/geo_lat/geo_lng/geo_radius_m；任一时间或围栏非法不落库，直接请求同样拦截。
  - 发布时带队冲突返回 409 TIME_CONFLICT，并附 conflict:{student_id,student_name,account,activity_id,activity_title,type}（type ∈ enrollment_pending 本场待审 / enrollment_active 本场已通过 / leader 同期带队 / enrollment 同期已报名）。任一发布校验或冲突失败整笔回滚，不产生空壳活动、半成品或部分名单、围栏。
  - 核验方式 attendance_mode ∈ code（6 位现场码，默认）| qr（动态二维码，15 秒轮换），两种方式互不通用。
  - 写入兼容：activities.geo_lat/geo_lng/geo_radius_m 始终同步为首个围栏（fences 为空时 geo_lat/geo_lng 为 null、geo_radius_m 保留/默认 150）供旧代码与报表兼容；活动人数/记录查询不因多围栏 JOIN 重复计数。
  - 发布后（published/in/out）仍可由发布者 PATCH 调整 fences / attendance_mode / geo_lat / geo_lng / geo_radius_m / notes（保存即生效并 version+1；切换方式立即作废旧码并写审计 activity_field_settings，detail 含 attendance_mode/mode_changed/geo_radius_m/geo_changed/fences_changed/fence_count/fences；调整围栏不改写旧考勤事件快照，也不停用当前现场码/二维码轮次）；改围栏沿用与草稿相同的逐项校验与至少 1 处限制，失败 422 整笔回滚。title/campus/place/task/standard/capacity/start_at/end_at/signup_start/deadline 仍锁定（409 FIELD_LOCKED，field 指首个锁定字段，显式 null 改这些字段同样锁定）；leader_accounts 不可经 PATCH 修改（422 leader_accounts，请在活动详情调用 PUT /activities/:id/leader）。closed/cancelled 不可修改（409 INVALID_STATE）。
  网页端“现场定位围栏”通过高德地图选点：底图与 POI 为 GCJ-02，前端换算为 WGS84 后写入上述字段；坐标与半径也可用校区预设或手动填写。
GET /maps/config（需登录）返回 {enabled,key,service_host:"/api/v1/_AMapService",coordinate_system:"gcj02",storage_system:"wgs84",provider:"amap",message}；key 仅为高德 JS API Key（浏览器加载地图 SDK），Web 服务 Key 与 JS API 安全密钥只留在服务端。LJT_AMAP_JS_KEY、LJT_AMAP_WEB_KEY、LJT_AMAP_SECURITY_CODE 三者缺一时 enabled:false，前端降级。
GET /_AMapService/*path（公开 GET）高德 JS API 2.0 服务代理：仅允许 /v3/、/v4/，剔除客户端 jscode 并由服务端注入 LJT_AMAP_SECURITY_CODE（/v4/map/styles 走 webapi.amap.com，其余走 restapi.amap.com）。
GET /maps/search?keywords=&city=莆田（需登录）服务端用 Web 服务 Key 代理高德 POI 搜索，返回 {items:[{id,name,address,district,city,province,lng,lat}],count,query,city,source:"amap"}（GCJ-02，最多 8 条；keywords 1–60 字）。
GET /maps/regeo?lng=&lat=（需登录）逆地理编码（输入 GCJ-02），返回 {address,lng,lat,source:"amap"}。
  地图错误：422 VALIDATION_ERROR；503 MAPS_UNAVAILABLE（未配置）/ MAPS_QUOTA（额度或并发受限）；502 MAPS_AUTH_ERROR（Key 鉴权失败）/ MAPS_UPSTREAM。响应不回显任何 Key。
POST /activities/:id/actions {action:"publish"|"cancel"|"open"|"switch_out"|"close",reason,version,confirm_pending?:boolean}
  action=publish 仅草稿可执行，复用与 POST/PATCH 相同的四时间点、学期/同日、当前时间与至少 1 名带队人校验，并按草稿最终名单重新检查带队冲突；缺项/非法返回 422 VALIDATION_ERROR 精确 field，冲突返回 409 TIME_CONFLICT；失败整笔回滚，草稿状态、版本、字段与名单不变；成功写 activity_publish 审计。
  action=open：仅已发布、未开场、未逾期且处于可开场窗口（start_at ≤ now < end_at）的活动；带队学生与管理员均可开场。若本场仍有待审申请（pending_count>0）且请求未显式带 confirm_pending:true，返回 409 PENDING_APPLICATIONS（extra.pending_count、extra.confirm_pending_required:true），活动状态/版本/现场码/待审申请均不变；带 confirm_pending:true 确认后开场成功，剩余 pending 原子转为 state='expired'、last_action='expire'、ended_at=now、version+1，不建 records、不记缺勤，响应含 pending_expired（实际失效数），activity_open 审计 detail 含 pending_expired/confirmed_pending。开场后停止审核：GET applications 与 POST applications/:eid 均返回 409，剩余申请不能再被通过或拒绝。无待审时可直接开场（pending_expired=0）。
  action=cancel（published 且 now<start_at，须 reason）与 action=close（未开展 unstarted 或 in/out 提前结束/正常结场）：待审申请统一转为 state='cancelled'、last_action='release'、ended_at=now、version+1，不建 records、不产生缺勤/考勤事件；cancel 与 not-started close 仍按原规则删除该场 records 并将 active 报名置 cancelled/release，提前结场沿用原记录核对规则（active 报名行保持 active，记录按结场判定）。已开场、已关闭、已撤销的活动不能再审核。
  到期未开场收尾：活动到达计划结束时间（now ≥ end_at）且仍 published 未开场时，审核与 GET applications 一律 409；finalizeDue 触发点（GET /state、GET applications、审核被拒后的兜底收尾等）会把该场 pending 申请收尾为 state='expired'、last_action='expire'、ended_at=now、version+1，不生成 records/缺勤，活动状态不自动改变（仍由管理员以 close+reason 关闭未开展场次）。
POST /activities/:id/import-participants {accounts:string[],preview?:boolean}
  本学期有管理权的发布者可在 published 或 in 阶段且计划结束前补录。preview=true 只预检名单，不写入报名或占位。确认时重新校验。按实际新增人数计名额，超额整批返回 422。成功响应中的 result 列出 added、upgraded_from_pending、already_active、is_leader、not_found、time_conflict、count、capacity、remaining。未找到账号不占位。
  新建或编辑活动时 pre_enroll_accounts 表示预设名单。草稿只保存名单，发布时再校验并导入。成功导入的学生直接进入 active 状态，不需要审批，也不能主动取消。
PUT /activities/:id/enrollment {active:boolean, expected_state?:"pending"|"active", version?:number}
  当前学期、非 draft 活动。演示学生可报名本院或校级活动，自注册学生可以跨学院申请，新申请须符合发布对象，否则返回 403 FORBIDDEN；报名区间按服务器时钟判定：signup_start=null 的存量活动按“发布即开放”兼容（不把 deadline 当开始）。本场任一带队人返回 409 LEADER_CONFLICT（同一学生不能既是带队人又是参与者）。
  active=true：提交待审申请，不占正式名额、不建 records、joined=false，须由本场带队人审核通过后才进入正式名单。
    - 幂等：本人已有 pending → 返回 already:true（复用同一行、版本不递增、不提示新成功、joined=false、enrollment_state="pending"）；本人已有 active → 返回 already:true（joined=true、count 含本人、带现有 version/action 与 record_id）。两者均不新增行、不创建记录。
    - 否则须活动 published、signup_start(或旧 null) ≤ now < deadline，且 checkSeat 通过：名额仅计 active；冲突按本人其他已发布/进行中活动的 active 报名或带队安排按半开区间判定，相邻时段（首尾相接）允许；活动进行中/已结束/已撤销分别返回 409 PHASE_CHANGED / INVALID_STATE。错误码：409 SIGNUP_NOT_OPEN（now<signup_start）、DEADLINE_PASSED（now>=deadline 或 deadline 为空）、FULL（仅 active 满员；extra.capacity,count）、TIME_CONFLICT（extra.conflict{activity_id,title,start_at,end_at,overlap_start,overlap_end}）、PHASE_CHANGED、INVALID_STATE、LEADER_CONFLICT；活动不存在/非当前学期/草稿返回 404 NOT_FOUND。
    - 成功写入或复用同一行（UNIQUE(activity_id,student_id)）：state='pending'、last_action='apply'、enrolled_at=now、ended_at=null、version+1（首次为 1），不创建 records；返回 {ok,id,version,activity_id,count,joined:false,enrollment_state:"pending",enrollment_action:"apply",already:false}。
  active=false 只允许撤回申请。
    - pending 且 published 且仍在报名期时，校验 expected_state 和 version，更新为 left / withdraw，并递增版本。报名截止后返回 409 DEADLINE_PASSED。
    - active 包括审核通过、直接导入和历史有效报名。无论是否携带版本都不能取消。迟到的 pending 撤回请求返回 409 STATE_CHANGED，过期版本返回 409 STALE_VERSION，其余返回 409 ENROLLMENT_CONFIRMED。保留名额、考勤和劳动记录。
    - 无报名行或已退出、被拒绝、失效时，返回 already=true。历史 left/cancel 仅作兼容展示，重新申请须重新符合发布范围。
    - 报名、审批、改派和名单导入按学生学期行、活动、报名的顺序加锁。无带队人时暂停新申请，返回 409 LEADER_REQUIRED。
  迁移：enrollments 增加 last_action text NOT NULL DEFAULT ''（apply/withdraw/cancel/approve/reject/expire/release），幂等 ALTER TABLE ADD COLUMN IF NOT EXISTS 兼容旧库；历史行不改写状态、默认空串。
  迁移（P0C 多围栏与快照，均幂等）：新增 activity_fences(id text PK, activity_id text NOT NULL REFERENCES activities(id) ON DELETE CASCADE, name text NOT NULL, lat double precision NOT NULL, lng double precision NOT NULL, radius_m int NOT NULL, sort_order int NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now()) 及索引 (activity_id, sort_order, id)。已有单点活动（activities.geo_lat/geo_lng 非空且尚无围栏行）回填恰好一条围栏：id='F-'||activity_id||'-01'、名称取 place（空/纯空白则“活动场地”）、中心与半径照抄旧 geo_*（半径/中心不漂移），重复启动/迁移不重复插、不覆盖已有多围栏、不丢旧点；无坐标活动不回填。attendance_events 增加 fence_id text NOT NULL DEFAULT ''、fence_name text NOT NULL DEFAULT ''、radius_m int、tolerance_m double precision；geo_rejections 增加 fence_id text NOT NULL DEFAULT ''、fence_name text NOT NULL DEFAULT ''。旧考勤事件与旧拦截行保持空快照，按上条兼容口径读取，绝不伪造围栏名或补写历史。
GET /state 中非草稿活动的 publisher_name 取首次发布操作人，缺少发布日志时沿用活动所属账号的显示名 owner_name。

个人学生账号通过 POST /me/selfie 提交现场自拍，GET /me/selfie 仅返回本人的头像。微信小程序首次完成自拍或已有头像时通过 POST /me/wechat {code} 关联当前微信身份，后续可用 POST /sessions/wechat {code} 恢复登录。code 由微信登录接口临时签发。相机权限在拍摄时单独申请。

带队计时仅在正常结场事务中生成，按 opened_at 至 min(closed_at,end_at) 的完整分钟计入每位带队学生。未开展、撤销和新版上线前已结场的活动不补算。带队不创建报名或打卡事件，不占名额，不支持补签。与本人有效时段重叠时不重复计入并记录审计日志。GET /my-history 的带队条目使用 record_id 作标识，enrollment_id 为空，enrollment_state 和 time_source 为 leader，effective_start、effective_end 为实际计入区间。

GET /activities/:id/applications
  权限与阶段：仅本场在任学生带队人，或同院管理员/原发布者 host 只读查看办理进度；其他角色、无关/外院学生、已撤权者返回 403 FORBIDDEN；活动不存在返回 404 NOT_FOUND。仅当前学期、status='published' 且 now < end_at 的活动可读取，否则返回 409 PHASE_CHANGED（草稿、已开场 in/out、已结束 closed、已撤销 cancelled、到达 plan end_at 均停止）。
  只返回本场待审（state='pending'）申请，按提交先后 (enrolled_at, id) 排序；每项返回 {id,version,name,class_name,account,student_no,applied_at,avatar?}，avatar 是学生当前自拍头像的 JPEG 缩略图（Data URI），未上传则省略，不返回其他活动、学分、定位轨迹、证据、个人劳动记录或联系方式。队列为空时 items=[]。
  响应 {items:[...],pending_count,count,capacity,activity:{id,title,start_at,end_at,status,version}}；pending_count 仅计 pending，count 仅计 active。审核人进入审核页时再加载明细/轮询。
POST /activities/:id/applications/:eid {approve:boolean, version:number}（写入需 Idempotency-Key）
  仅本场在任学生带队人可审批；管理员（admin/host/audit）不可审批（403 FORBIDDEN，"仅本场带队人可审核报名"）。锁内重读角色与带队关系，撤权/改派立即生效（403 FORBIDDEN）；不能审核本人申请（403 FORBIDDEN）；申请人须为 student，演示学生须同院，自注册学生允许跨院（身份不符返回 409 INVALID_APPLICANT）。申请必须仍为 pending 且 version 与当前一致，否则 409 STALE_VERSION（extra.current_state/current_version/current_action；已撤回、已拒绝、已通过、已失效、活动撤销/结场后的剩余申请及旧版本重放均返回该码）。随后校验活动仍 published 且 now < end_at，否则 409 PHASE_CHANGED（已开场/已结束/已撤销/到达计划结束时间）。
  approve=true：再执行 checkSeat：本场带队人不可参加（409 LEADER_CONFLICT）、名额（仅计 active；满员 409 FULL 带 capacity,count，待审申请保留）、同期冲突（本人其他已发布/进行中活动的 active 报名或带队安排，半开区间、相邻时段允许；409 TIME_CONFLICT 带 conflict{activity_id,title,start_at,end_at,overlap_start,overlap_end}）、活动时间须完整；同一学生不能既是带队人又是参与者。成功后原子更新 enrollment：state='active'、last_action='approve'、ended_at=null、version+1；恰好插入一条 records（status='active', completion='pending'）与一条初始 record_history（actor=审批人姓名，action="报名审核"，note 含审批人与申请版本）；写审计 enrollment_review（object_type=activity, object_id=活动id；detail 含 enrollment_id,result:"active",decision:"approve",approver_id,approver_name,application_version,version,student_id,record_id,processed_at；与业务在同一事务提交，不依赖前端缓存）。
  approve=false：不查名额/冲突，enrollment 置 state='rejected'、last_action='reject'、ended_at=now、version+1，不建 records/history；审计 enrollment_review detail 含 result:"rejected",decision:"reject",approver_id,approver_name,application_version,version,student_id,processed_at（无 record_id）。
  成功返回 {ok,id,activity_id,enrollment_state:"active"|"rejected",enrollment_action:"approve"|"reject",pending_count,count,version,record_id?}（version 为更新后的申请版本，record_id 仅通过时返回）；失败整笔回滚，不改申请/名额/记录/审计。审批与劳动核实、认定、学分流程完全独立。
  并发语义：同一申请两名带队人同时通过（或一通过一拒绝）只提交一次，另一端 409 STALE_VERSION；最后 1 个名额多份申请并发通过只成功一次，其余 409 FULL 且不超额、不产生多余记录；同一学生两场重叠活动并发通过最多成功一场（其余 409 TIME_CONFLICT，无记录），相邻时段允许；撤回与通过并发串行化，迟到的撤回（expected_state='pending' 或旧 version）返回 409 STATE_CHANGED/STALE_VERSION，不得取消已通过报名。
POST /activities/:id/rounds {} 按活动 attendance_mode 只返回一种凭证，同轮复用：
  code 模式 {ok,activity_id,kind,method:"code",code:6位数字,expires_at,round_id,reused,remaining_seconds,ttl_seconds:60}（无 qr_payload）；错码/旧码 422 CODE_INVALID。
  qr 模式 {ok,activity_id,kind,method:"qr",qr_payload:"ljt|qr|2|<活动id>|<in或out>|<round_id>|<令牌>",expires_at,round_id,reused,remaining_seconds,ttl_seconds:15}（无 code）；令牌为 24 字节随机数的 base64url。旧轮次有效令牌 422 EXPIRED_CODE（不罚），伪造/错场/错阶段/错令牌 422 QR_INVALID（计失败）。
  新轮次、切换阶段/结场/切换核验方式均作废旧轮次（仅调整围栏不换轮次）；连续失败 5 次锁 60 秒（429），成功后清零。
新版通过 POST /attendance/challenge 获取一次性凭证，再向 POST /activities/:id/attendance 或 POST /attendance/submit 发送 {challenge,sealed}。扫码前准备位置，计时期间不持续定位。以下明文格式仅适用于过渡期允许的旧会话。
POST /activities/:id/attendance {kind:"in"|"out",code:"6位现场码或完整 qr_payload",method:"scan"|"manual",lat,lng,accuracy} + 请求头 X-Device-Id（8–64 位 [A-Za-z0-9_-]）
  方式不匹配返回 409 METHOD_MISMATCH：qr 模式必须 method:"scan"；code 模式必须 method:"manual"。
  成功：{ok,id,event_id,kind,server_at,method,already,geo:{status:"ok",distance_m,accuracy_m,radius_m,tolerance_m,allowed_m,fence_id,fence_name}}（distance_m 为到命中围栏中心的距离，其余为命中围栏当时半径/容差/最远允许值快照）。重复同阶段 already:true 返回原事件回执与原 geo 快照（使用事件当时的 radius_m/fence_id/fence_name/tolerance_m/allowed_m，不跟随后续活动围栏调整；旧事件缺快照时 radius_m 回退活动当前半径口径且不返回 fence_name/tolerance_m/allowed_m）。
  多围栏判定（服务端唯一判定）：对每处有效围栏（坐标合法、半径 30–500、非 0,0）独立按原规则判定——accuracy∈[1,80] 米；Haversine(WGS84) 距离 d ≤ 该处半径 + min(accuracy/2,20,该处半径/2) 通过，全程使用未取整数值严格比较（d 恰等于 allowed 通过，稍超拒绝，不因四舍五入放行）。任一围栏通过即位置通过；多处命中选距中心最近（distance_m 最小）的一处，平局按围栏 id 字典序。全部未命中且精度合格时，按 distance_m − allowed_m 最小（离有效边界最近）的一处解释原因，平局按 id；不得套用最大半径/其他点容差，也不尝试多种坐标解释后择优。签到与签退可命中不同围栏（同一学生相邻成功定位仍按 >1 公里且隐含速度 >300km/h 判瞬移）。签到、签退各自校验；同活动同设备摘要只能对应 1 名学生；任一不通过均不写考勤事件，只写拦截记录（geo_rejections 记录所选围栏 radius_m/fence_id/fence_name，仍不存原始经纬度）；连续 8 次拦截锁定 60 秒（429）。
  成功事件快照：attendance_events 保存命中围栏 fence_id/fence_name/radius_m/tolerance_m 与距离、精度、原始经纬度（不外发）、设备摘要；record_history 备注与审计 attendance_in/out 使用命中围栏名与半径快照。调整活动围栏不改写已发生事件/记录/回执重放的快照。GEO_NOT_CONFIGURED 以有效围栏数为 0 为准。
  错误：422 GEO_REQUIRED / GEO_INVALID / GEO_ACCURACY_LOW(field=accuracy,accuracy_m,min_accuracy_m=1,max_accuracy_m=80,distance_m) / GEO_OUT_OF_RANGE(field=lat,distance_m,exceeded_m,fence_id,fence_name,radius_m,tolerance_m,allowed_m,accuracy_m；distance_m 为到所选围栏中心距离，exceeded_m 为 distance_m−allowed_m，message 含“距{围栏名}中心 X 米”“超出范围约 Y 米”两个数值) / DEVICE_REQUIRED(field=X-Device-Id) / GEO_TELEPORT(jump_distance_m,elapsed_seconds,speed_kmh)；409 DEVICE_SHARED / GEO_NOT_CONFIGURED；429 TOO_MANY_REQUESTS(retry_after)。low_accuracy/missing_geo/invalid_geo 的判定与错误码保持，多围栏下诊断 distance_m/拦截日志所选围栏取最近中心 / 首围栏。
  设备标识：客户端本地生成并持久化随机串，经 X-Device-Id 发送；服务端仅存 sha256 摘要，不回显。
POST /activities/:id/completion {ids:[记录id],done:boolean,note}
POST /records/:id/case {action:"submit"|"return"|"verify",start_at,end_at,note,version} 学生提交或补充，带队退回或核实，核实填写实际时间与依据，带队也可主动核实异常，审核人可退回
POST /decisions 以及 POST /decisions/preview {items:[{id,version}],action:"approve"|"reject",reason} 通过以核实区间优先。preview 返回 {before,after} 数字表示单人学期变更前后分钟
POST /credits {student_id,version,action:"grant"|"revoke",reason}
GET /reports/terms 和 /reports/activities 返回 UTF-8 BOM CSV，支持 class_name,activity_id 查询条件。活动一人一条记录；多围栏/多条考勤仅在同一记录上按签到与签退各一事件，不产生重复人次或重复行。
活动样本至少含6场未来可报名（渭庄社区清扫、校园花圃养护、图书馆书架整理、操场清洁、食堂志愿服务、自行车整理）、一场正在签到（A-LIVE1，默认 6 位现场码模式；A-103/A-106/A-109 为动态二维码模式），多位学生和足量历史数据。姓名均虚构。
