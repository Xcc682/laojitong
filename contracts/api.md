# 劳纪通比赛版联调协议
本文件是 PRD / PLAN 的实现契约。/api/v1 前缀，Bearer token，时间 ISO8601 带时区，ID 字符串。无外层 data。错误 HTTP 4xx/5xx {code,message} 中文。空数组 []。所有写入带 Idempotency-Key。单学期模拟数据。
POST /sessions {account,password} 返回 {token,user}。本地演示 admin / stu1 / stu2，统一密码 demo123。管理员使用一个管理端，学生带队无需更换账号。
GET /state 返回完整当前用户可见数据（学生仅自己的记录和报名，学生也有所有已发布活动，管理员管理本院全部活动和记录，旧 host 仅本人活动，旧 audit 仅本院审核）。格式
```
{user,server_time,activities:Activity[],records:Record[],students:Student[]}
User {id,name,role:"admin"|"host"|"audit"|"student",class_name}
Student {id,name,class_name,minutes,credit:"below"|"eligible"|"granted"|"pending"|"revoked",version}
Activity {id,title,campus,place,task,standard,notes,capacity,start_at,end_at,signup_start,deadline,status:"draft"|"published"|"in"|"out"|"closed"|"cancelled",count,joined:boolean,version,reason,closed_at,geo_radius_m,attendance_mode:"code"|"qr",enrollment_state:"pending"|"active"|"rejected"|"left"|"expired"|"cancelled"|null,enrollment_action:"apply"|"withdraw"|"cancel"|"approve"|"reject"|"expire"|"release"|null,enrollment_version:number|null,pending_count?:number}
  管理端额外可见精确场地坐标 geo_lat,geo_lng（学生端不返回）；草稿未填时 geo_lat/geo_lng 为 null。
  start_at/end_at/signup_start/deadline 均为带时区的 ISO8601（按北京时间展示与回读，精确到秒），三个发布入口与 GET /state 回显一致。存量已发布活动缺少 signup_start 时回显 null，按“发布即开放”兼容：不回填虚假历史时间，也绝不把 deadline 当作 signup_start。joined 仅当查看者本人 enrollment_state=active 时为 true；pending/rejected/left/expired/cancelled 与未报名均为 false。count 始终只统计 state='active' 的正式报名；pending 不占名额、不计入 count。
  学生查看者在每场活动读取本人 enrollment_state、enrollment_action（区分 apply 提交 / withdraw 已撤回待审申请 / cancel 已取消正式报名 / approve 已通过 / reject 未通过 / expire 活动已失效 / release 活动撤销或关闭；历史行 last_action='' 返回 null）与 enrollment_version（本人报名行乐观版本，无报名行或非学生为 null）。旧 active 报名行（last_action=''）保持有效，无需补审。带队人与管理员（含原发布者 host）对可管理/带队活动额外读取 pending_count（仅计 state='pending'）；其他学生不返回该字段。
  报名状态口径：
  | state | 申请人展示 | 占名额 | 本场正式劳动记录 | 现场考勤 |
  |---|---|---|---|---|
  | 无行 | 未开放 / 可报名 / 已截止 | 否 | 无 | 否 |
  | pending | 待带队人审核（last_action=apply） | 否 | 无 | 否（即使拿到现场码也返回 403 NOT_ENROLLED） |
  | active | 已报名（last_action=approve，旧行为空） | 是 | 恰好 1 条（status=active, completion=pending） | 进入阶段且通过核验后允许 |
  | rejected | 未通过（last_action=reject） | 否 | 无 | 否 |
  | left | 已撤回（withdraw）或已取消报名（cancel） | 否 | withdraw 无；cancel 删除原记录 | 否 |
  | expired | 已失效（开场后剩余申请或到期未开场；last_action=expire） | 否 | 无 | 否 |
  | cancelled | 活动已撤销 / 未开展关闭 / 提前结场结束待审（last_action=release） | 否 | 不建新记录；正式记录按撤销/结场原规则处理 | 否 |
  pending/rejected/expired/cancelled/left 不计入正式人数、名单、学分、考勤资格与导出人次。
Record 每个有效报名一条 {id,activity_id,student_id,name,class_name,in_at,out_at,completion:"pending"|"done"|"fail",completion_note,status:"active"|"exception"|"ready"|"submitted"|"returned"|"verified"|"approved"|"rejected",suggested:number,minutes:number,version,case_note,proposed_start,proposed_end,verified_start,verified_end,evidence,reason,history:[{at,actor,action,note}],geo_in,geo_out,geo_radius_m,geo_rejections,geo_rejection_count}
  geo_in/geo_out：无对应考勤事件为 null；有事件时为 {status:"ok"|"unrecorded",distance_m,accuracy_m,radius_m}（不含原始经纬度）。
  geo_rejections：最近至多 5 条被拦截的定位/设备校验尝试 [{at,kind:"in"|"out",result,distance_m?,accuracy_m?}]；result ∈ out_of_range|low_accuracy|missing_geo|invalid_geo|device_missing|device_shared|geo_jump；geo_rejection_count 为总次数。
```
所有写入成功返回 {ok:true} 或至少包含 id 的对象，前端重新拉 state。提交时间使用 ISO 字符串，缺失为 null 或空串。
PUT /activities/:id/leader {accounts:string[],version:number} 保存完整带队名单，空数组撤回全部。只允许管理本场的管理员或兼容的原发布者操作，支持 published/in/out；draft/closed/cancelled 返回 409 INVALID_STATE。旧版单账号请求 {account,version} 仍兼容，但本场名单已有 ≥2 名带队人时返回 409 MULTIPLE_LEADERS，不能借旧请求覆盖或清空多人名单。
  名单去重、只允许本院 role=student 的账号（含外院、管理员、不存在或空账号时整批 422 VALIDATION_ERROR，field=accounts 并在 message 指明无效账号，不部分覆盖）；version 须等于当前版本（409 STALE_VERSION）；整批名单校验冲突：本人本场待审/已通过报名、同期已带队、同期已通过报名其他活动均返回 409 TIME_CONFLICT（message 与 conflict 对象指明学生与冲突活动），同一学生不能既是参与者又是带队人；相邻时段不冲突，其他活动待审申请不占用名额。带待审申请时不允许移除到 0 名带队人（409 LEADER_REQUIRED，message 含“待审”，extra.pending_count 为待审数）；替换为其他 ≥1 名带队人在单事务内原子生效，原待审申请保留且新带队人可立即审批。撤权立即生效并作废旧现场码与旧二维码轮次（stopCodes），写审计 activity_leader（detail 含 from/to/added/removed）。
GET /state 管理员的 students 增加 account，管理活动的用户可见 leaders:[{id,name,account}]。学生仅见每场自己的 leading 布尔值、enrollment_state/enrollment_action/enrollment_version；带队场次不生成本人劳动记录。进行中可见 arrived/departed 汇总，可调用本场 rounds 和 actions 的 open、switch_out；可管理或带队者（含原发布者 host）可见每场 pending_count（仅统计 pending），count 仅统计 active。

POST /activities {title,campus,place,task,standard,notes,capacity,start_at,end_at,signup_start,deadline,leader_accounts:string[],publish:boolean,geo_lat,geo_lng,geo_radius_m,attendance_mode}，PATCH /activities/:id 同上 + version
  发布校验（POST publish=true、PATCH 草稿 publish=true、POST /activities/:id/actions publish 三条路径共用）：
  - 四个时间点齐全且 signup_start < deadline <= start_at < end_at；活动开始与结束须为同一自然日且在本学期内；deadline 须晚于服务器当前时间；新发布至少 1 名带队人。草稿允许缺项，但已填时间/围栏/名单身份须合法；草稿保存不查带队时段冲突，发布时按最终名单重新校验整份名单。
  - 校验失败 422 VALIDATION_ERROR，field 精确指向首个错误字段：title/campus/place/capacity/leader_accounts/start_at/end_at/signup_start/deadline/task/standard/attendance_mode/geo_lat/geo_lng/geo_radius_m；任一时间非法不落库，直接请求同样拦截。
  - 发布时带队冲突返回 409 TIME_CONFLICT，并附 conflict:{student_id,student_name,account,activity_id,activity_title,type}（type ∈ enrollment_pending 本场待审 / enrollment_active 本场已通过 / leader 同期带队 / enrollment 同期已报名）。任一发布校验或冲突失败整笔回滚，不产生空壳活动、半成品或部分名单。
  - 草稿编辑（PATCH 草稿）：未传字段保持原值；显式 null（start_at/end_at/signup_start/deadline/leader_accounts 等）或空数组/空串清空。草稿发布失败保留草稿状态、版本、字段与名单不变。
  - 核验方式 attendance_mode ∈ code（6 位现场码，默认）| qr（动态二维码，15 秒轮换），两种方式互不通用。
  - 位置字段：geo_lat∈[-90,90]、geo_lng∈[-180,180]（WGS84，不能为 0,0）、geo_radius_m∈[30,500] 默认 150；草稿可暂不填，发布必填。
  - 发布后（published/in/out）仍可由发布者 PATCH 调整 attendance_mode / geo_lat / geo_lng / geo_radius_m / notes（保存即生效；切换方式立即作废旧码并写审计 activity_field_settings）；title/campus/place/task/standard/capacity/start_at/end_at/signup_start/deadline 仍锁定（409 FIELD_LOCKED，field 指首个锁定字段，显式 null 改这些字段同样锁定）；leader_accounts 不可经 PATCH 修改（422 leader_accounts，请在活动详情调用 PUT /activities/:id/leader）。closed/cancelled 不可修改（409 INVALID_STATE）。
  网页端“现场定位围栏”通过高德地图选点：底图与 POI 为 GCJ-02，前端换算为 WGS84 后写入上述字段；坐标与半径也可用校区预设或手动填写。
GET /maps/config（需登录）返回 {enabled,key,service_host:"/api/v1/_AMapService",coordinate_system:"gcj02",storage_system:"wgs84",provider:"amap",message}；key 仅为高德 JS API Key（浏览器加载地图 SDK），Web 服务 Key 与 JS API 安全密钥只留在服务端。LJT_AMAP_JS_KEY、LJT_AMAP_WEB_KEY、LJT_AMAP_SECURITY_CODE 三者缺一时 enabled:false，前端降级。
GET /_AMapService/*path（公开 GET）高德 JS API 2.0 服务代理：仅允许 /v3/、/v4/，剔除客户端 jscode 并由服务端注入 LJT_AMAP_SECURITY_CODE（/v4/map/styles 走 webapi.amap.com，其余走 restapi.amap.com）。
GET /maps/search?keywords=&city=莆田（需登录）服务端用 Web 服务 Key 代理高德 POI 搜索，返回 {items:[{id,name,address,district,city,province,lng,lat}],count,query,city,source:"amap"}（GCJ-02，最多 8 条；keywords 1–60 字）。
GET /maps/regeo?lng=&lat=（需登录）逆地理编码（输入 GCJ-02），返回 {address,lng,lat,source:"amap"}。
  地图错误：422 VALIDATION_ERROR；503 MAPS_UNAVAILABLE（未配置）/ MAPS_QUOTA（额度或并发受限）；502 MAPS_AUTH_ERROR（Key 鉴权失败）/ MAPS_UPSTREAM。响应不回显任何 Key。
POST /activities/:id/actions {action:"publish"|"cancel"|"open"|"switch_out"|"close",reason,version,confirm_pending?:boolean}
  action=publish 仅草稿可执行，复用与 POST/PATCH 相同的四时间点、学期/同日、当前时间与至少 1 名带队人校验，并按草稿最终名单重新检查带队冲突；缺项/非法返回 422 VALIDATION_ERROR 精确 field，冲突返回 409 TIME_CONFLICT；失败整笔回滚，草稿状态、版本、字段与名单不变；成功写 activity_publish 审计。
  action=open：仅已发布、未开场、未逾期且处于可开场窗口（start_at-15 分钟 ≤ now < end_at）的活动；带队学生与管理员均可开场。若本场仍有待审申请（pending_count>0）且请求未显式带 confirm_pending:true，返回 409 PENDING_APPLICATIONS（extra.pending_count、extra.confirm_pending_required:true），活动状态/版本/现场码/待审申请均不变；带 confirm_pending:true 确认后开场成功，剩余 pending 原子转为 state='expired'、last_action='expire'、ended_at=now、version+1，不建 records、不记缺勤，响应含 pending_expired（实际失效数），activity_open 审计 detail 含 pending_expired/confirmed_pending。开场后停止审核：GET applications 与 POST applications/:eid 均返回 409，剩余申请不能再被通过或拒绝。无待审时可直接开场（pending_expired=0）。
  action=cancel（published 且 now<start_at，须 reason）与 action=close（未开展 unstarted 或 in/out 提前结束/正常结场）：待审申请统一转为 state='cancelled'、last_action='release'、ended_at=now、version+1，不建 records、不产生缺勤/考勤事件；cancel 与 not-started close 仍按原规则删除该场 records 并将 active 报名置 cancelled/release，提前结场沿用原记录核对规则（active 报名行保持 active，记录按结场判定）。已开场、已关闭、已撤销的活动不能再审核。
  到期未开场收尾：活动到达计划结束时间（now ≥ end_at）且仍 published 未开场时，审核与 GET applications 一律 409；finalizeDue 触发点（GET /state、GET applications、审核被拒后的兜底收尾等）会把该场 pending 申请收尾为 state='expired'、last_action='expire'、ended_at=now、version+1，不生成 records/缺勤，活动状态不自动改变（仍由管理员以 close+reason 关闭未开展场次）。
PUT /activities/:id/enrollment {active:boolean, expected_state?:"pending"|"active", version?:number}
  仅本院学生、当前学期、非 draft 活动；报名区间按服务器时钟判定：signup_start=null 的存量活动按“发布即开放”兼容（不把 deadline 当开始）。本场任一带队人返回 409 LEADER_CONFLICT（同一学生不能既是带队人又是参与者）。
  active=true：提交待审申请，不占正式名额、不建 records、joined=false，须由本场带队人审核通过后才进入正式名单。
    - 幂等：本人已有 pending → 返回 already:true（复用同一行、版本不递增、不提示新成功、joined=false、enrollment_state="pending"）；本人已有 active → 返回 already:true（joined=true、count 含本人、带现有 version/action 与 record_id）。两者均不新增行、不创建记录。
    - 否则须活动 published、signup_start(或旧 null) ≤ now < deadline，且 checkSeat 通过：名额仅计 active；冲突按本人其他已发布/进行中活动的 active 报名或带队安排按半开区间判定，相邻时段（首尾相接）允许；活动进行中/已结束/已撤销分别返回 409 PHASE_CHANGED / INVALID_STATE。错误码：409 SIGNUP_NOT_OPEN（now<signup_start）、DEADLINE_PASSED（now>=deadline 或 deadline 为空）、FULL（仅 active 满员；extra.capacity,count）、TIME_CONFLICT（extra.conflict{activity_id,title,start_at,end_at,overlap_start,overlap_end}）、PHASE_CHANGED、INVALID_STATE、LEADER_CONFLICT；活动不存在/外院/非当前学期/草稿返回 404 NOT_FOUND。
    - 成功写入或复用同一行（UNIQUE(activity_id,student_id)）：state='pending'、last_action='apply'、enrolled_at=now、ended_at=null、version+1（首次为 1），不创建 records；返回 {ok,id,version,activity_id,count,joined:false,enrollment_state:"pending",enrollment_action:"apply",already:false}。
  active=false：区分待审撤回（withdraw）与已通过取消（cancel），返回 {ok,id?,activity_id,version,count,joined:false,already,enrollment_state,enrollment_action}；count 为操作后的 active 人数。
    - 当前 pending：若带 expected_state 且非 "pending" → 409 STATE_CHANGED；若带 version 且与当前版本不一致 → 409 STALE_VERSION；否则 state='left'、last_action='withdraw'、ended_at=now、version+1，不删除记录（无 records），返回 enrollment_state="left"、enrollment_action="withdraw"、already=false。
    - 当前 active：若带 expected_state 非 "active"（例如旧页面按待审撤回发送 expected_state="pending"）→ 409 STATE_CHANGED；若带 version 且不匹配 → 409 STALE_VERSION；否则沿用原取消规则（须 published 且 now < deadline，否则 409 DEADLINE_PASSED / PHASE_CHANGED），state='left'、last_action='cancel'、ended_at=now、version+1 并删除该 enrollment_id 的 records，返回 enrollment_state="left"、enrollment_action="cancel"、already=false。
    - 无报名行，或当前已是 left/rejected/expired/cancelled：幂等返回 already:true（enrollment_state 为当前值或 null，enrollment_action 为 last_action 或 null，无行时 version=0）；绝不把已通过报名静默改成 left。
    - 兼容：旧客户端省略 expected_state/version 时，对 pending 仍执行撤回、对 active 仍视为取消报名（受原截止规则约束）；新版前端应在撤回/取消时携带 expected_state 与 version，避免设备上的迟到撤回误取消刚通过的报名。撤回与通过并行时按固定锁顺序串行（先学生学期行、再活动行、再 enrollment 行）：通过先提交则撤回得 409 STATE_CHANGED，撤回先提交则通过得 409 STALE_VERSION。
  迁移：enrollments 增加 last_action text NOT NULL DEFAULT ''（apply/withdraw/cancel/approve/reject/expire/release），幂等 ALTER TABLE ADD COLUMN IF NOT EXISTS 兼容旧库；历史行不改写状态、默认空串。
GET /activities/:id/applications
  权限与阶段：仅本场在任学生带队人，或同院管理员/原发布者 host 只读查看办理进度；其他角色、无关/外院学生、已撤权者返回 403 FORBIDDEN；活动不存在返回 404 NOT_FOUND。仅当前学期、status='published' 且 now < end_at 的活动可读取，否则返回 409 PHASE_CHANGED（草稿、已开场 in/out、已结束 closed、已撤销 cancelled、到达 plan end_at 均停止）。
  只返回本场待审（state='pending'）申请，按提交先后 (enrolled_at, id) 排序；每项仅返回 {id,version,name,class_name,account,applied_at}，不返回其他活动、学分、定位轨迹、证据、个人劳动记录或联系方式。队列为空时 items=[]。
  响应 {items:[...],pending_count,count,capacity,activity:{id,title,start_at,end_at,status,version}}；pending_count 仅计 pending，count 仅计 active。审核人进入审核页时再加载明细/轮询。
POST /activities/:id/applications/:eid {approve:boolean, version:number}（写入需 Idempotency-Key）
  仅本场在任学生带队人可审批；管理员（admin/host/audit）不可审批（403 FORBIDDEN，"仅本场带队人可审核报名"）。锁内重读角色与带队关系，撤权/改派立即生效（403 FORBIDDEN）；不能审核本人申请（403 FORBIDDEN）；申请人须为同院 student（否则 409 INVALID_APPLICANT）。申请必须仍为 pending 且 version 与当前一致，否则 409 STALE_VERSION（extra.current_state/current_version/current_action；已撤回、已拒绝、已通过、已失效、活动撤销/结场后的剩余申请及旧版本重放均返回该码）。随后校验活动仍 published 且 now < end_at，否则 409 PHASE_CHANGED（已开场/已结束/已撤销/到达计划结束时间）。
  approve=true：再执行 checkSeat：本场带队人不可参加（409 LEADER_CONFLICT）、名额（仅计 active；满员 409 FULL 带 capacity,count，待审申请保留）、同期冲突（本人其他已发布/进行中活动的 active 报名或带队安排，半开区间、相邻时段允许；409 TIME_CONFLICT 带 conflict{activity_id,title,start_at,end_at,overlap_start,overlap_end}）、活动时间须完整；同一学生不能既是带队人又是参与者。成功后原子更新 enrollment：state='active'、last_action='approve'、ended_at=null、version+1；恰好插入一条 records（status='active', completion='pending'）与一条初始 record_history（actor=审批人姓名，action="报名审核"，note 含审批人与申请版本）；写审计 enrollment_review（object_type=activity, object_id=活动id；detail 含 enrollment_id,result:"active",decision:"approve",approver_id,approver_name,application_version,version,student_id,record_id,processed_at；与业务在同一事务提交，不依赖前端缓存）。
  approve=false：不查名额/冲突，enrollment 置 state='rejected'、last_action='reject'、ended_at=now、version+1，不建 records/history；审计 enrollment_review detail 含 result:"rejected",decision:"reject",approver_id,approver_name,application_version,version,student_id,processed_at（无 record_id）。
  成功返回 {ok,id,activity_id,enrollment_state:"active"|"rejected",enrollment_action:"approve"|"reject",pending_count,count,version,record_id?}（version 为更新后的申请版本，record_id 仅通过时返回）；失败整笔回滚，不改申请/名额/记录/审计。审批与劳动核实、认定、学分流程完全独立。
  并发语义：同一申请两名带队人同时通过（或一通过一拒绝）只提交一次，另一端 409 STALE_VERSION；最后 1 个名额多份申请并发通过只成功一次，其余 409 FULL 且不超额、不产生多余记录；同一学生两场重叠活动并发通过最多成功一场（其余 409 TIME_CONFLICT，无记录），相邻时段允许；撤回与通过并发串行化，迟到的撤回（expected_state='pending' 或旧 version）返回 409 STATE_CHANGED/STALE_VERSION，不得取消已通过报名。
POST /activities/:id/rounds {} 按活动 attendance_mode 只返回一种凭证，同轮复用：
  code 模式 {ok,activity_id,kind,method:"code",code:6位数字,expires_at,round_id,reused,remaining_seconds,ttl_seconds:60}（无 qr_payload）；错码/旧码 422 CODE_INVALID。
  qr 模式 {ok,activity_id,kind,method:"qr",qr_payload:"ljt|qr|2|<活动id>|<in或out>|<round_id>|<令牌>",expires_at,round_id,reused,remaining_seconds,ttl_seconds:15}（无 code）；令牌为 24 字节随机数的 base64url。旧轮次有效令牌 422 EXPIRED_CODE（不罚），伪造/错场/错阶段/错令牌 422 QR_INVALID（计失败）。
  新轮次、切换阶段/结场/切换核验方式均作废旧轮次；连续失败 5 次锁 60 秒（429），成功后清零。
POST /activities/:id/attendance {kind:"in"|"out",code:"6位现场码或完整 qr_payload",method:"scan"|"manual",lat,lng,accuracy} + 请求头 X-Device-Id（8–64 位 [A-Za-z0-9_-]）
  方式不匹配返回 409 METHOD_MISMATCH：qr 模式必须 method:"scan"；code 模式必须 method:"manual"。
  成功：{ok,id,event_id,kind,server_at,method,already,geo:{status:"ok",distance_m,accuracy_m,radius_m,tolerance_m}}（重复同阶段 already:true 返回原回执，含原 geo）。
  定位/设备校验（服务端唯一判定）：accuracy∈[1,80] 米；Haversine(WGS84) 距离 d ≤ 半径 + min(accuracy/2,20,半径/2) 通过；签到、签退各自校验；同活动同设备摘要只能对应 1 名学生；同一学生与上一条成功定位相距 >1 公里且隐含速度 >300km/h 拒绝。任何不通过均不写考勤事件，只写入拦截记录；连续 8 次拦截锁定 60 秒（429）。
  错误：422 GEO_REQUIRED / GEO_INVALID / GEO_ACCURACY_LOW(field=accuracy,accuracy_m,max_accuracy_m=80) / GEO_OUT_OF_RANGE(field=lat,distance_m,radius_m,tolerance_m,allowed_m,accuracy_m) / DEVICE_REQUIRED(field=X-Device-Id) / GEO_TELEPORT(jump_distance_m,elapsed_seconds,speed_kmh)；409 DEVICE_SHARED / GEO_NOT_CONFIGURED；429 TOO_MANY_REQUESTS(retry_after)。
  设备标识：客户端本地生成并持久化随机串，经 X-Device-Id 发送；服务端仅存 sha256 摘要，不回显。
POST /activities/:id/completion {ids:[记录id],done:boolean,note}
POST /records/:id/case {action:"submit"|"return"|"verify",start_at,end_at,note,version} 学生提交或补充，带队退回或核实，核实填写实际时间与依据，带队也可主动核实异常，审核人可退回
POST /decisions 以及 POST /decisions/preview {items:[{id,version}],action:"approve"|"reject",reason} 通过以核实区间优先。preview 返回 {before,after} 数字表示单人学期变更前后分钟
POST /credits {student_id,version,action:"grant"|"revoke",reason}
GET /reports/terms 和 /reports/activities 返回 UTF-8 BOM CSV，支持 class_name,activity_id 查询条件。
活动样本至少含6场未来可报名（渭庄社区清扫、校园花圃养护、图书馆书架整理、操场清洁、食堂志愿服务、自行车整理）、一场正在签到（A-LIVE1，默认 6 位现场码模式；A-103/A-106/A-109 为动态二维码模式），多位学生和足量历史数据。姓名均虚构。
