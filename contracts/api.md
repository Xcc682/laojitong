# 劳纪通比赛版联调协议
本文件是 PRD / PLAN 的实现契约。/api/v1 前缀，Bearer token，时间 ISO8601 带时区，ID 字符串。无外层 data。错误 HTTP 4xx/5xx {code,message} 中文。空数组 []。所有写入带 Idempotency-Key。单学期模拟数据。
POST /sessions {account,password} 返回 {token,user}。本地演示 admin / stu1 / stu2，统一密码 demo123。管理员使用一个管理端，学生带队无需更换账号。
GET /state 返回完整当前用户可见数据（学生仅自己的记录和报名，学生也有所有已发布活动，管理员管理本院全部活动和记录，旧 host 仅本人活动，旧 audit 仅本院审核）。格式
```
{user,server_time,activities:Activity[],records:Record[],students:Student[]}
User {id,name,role:"admin"|"host"|"audit"|"student",class_name}
Student {id,name,class_name,minutes,credit:"below"|"eligible"|"granted"|"pending"|"revoked",version}
Activity {id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status:"draft"|"published"|"in"|"out"|"closed"|"cancelled",count,joined:boolean,version,reason,closed_at,geo_radius_m,attendance_mode:"code"|"qr"}
  管理端额外可见精确场地坐标 geo_lat,geo_lng（学生端不返回）；草稿未填时 geo_lat/geo_lng 为 null。
Record 每个有效报名一条 {id,activity_id,student_id,name,class_name,in_at,out_at,completion:"pending"|"done"|"fail",completion_note,status:"active"|"exception"|"ready"|"submitted"|"returned"|"verified"|"approved"|"rejected",suggested:number,minutes:number,version,case_note,proposed_start,proposed_end,verified_start,verified_end,evidence,reason,history:[{at,actor,action,note}],geo_in,geo_out,geo_radius_m,geo_rejections,geo_rejection_count}
  geo_in/geo_out：无对应考勤事件为 null；有事件时为 {status:"ok"|"unrecorded",distance_m,accuracy_m,radius_m}（不含原始经纬度）。
  geo_rejections：最近至多 5 条被拦截的定位/设备校验尝试 [{at,kind:"in"|"out",result,distance_m?,accuracy_m?}]；result ∈ out_of_range|low_accuracy|missing_geo|invalid_geo|device_missing|device_shared|geo_jump；geo_rejection_count 为总次数。
```
所有写入成功返回 {ok:true} 或至少包含 id 的对象，前端重新拉 state。提交时间使用 ISO 字符串，缺失为 null 或空串。
PUT /activities/:id/leader {accounts:string[],version:number} 保存完整带队名单，空数组撤回全部。只允许管理本场的管理员或兼容的原发布者操作，支持 published/in/out。旧版 account 单账号请求不能覆盖多人名单。名单去重、校验本院身份、参与冲突和活动版本后整批保存，删除成员使旧码失效。
GET /state 管理员的 students 增加 account，管理活动的用户可见 leaders:[{id,name,account}]。学生仅见每场自己的 leading 布尔值，带队场次不生成本人劳动记录。进行中可见 arrived/departed 汇总，可调用本场 rounds 和 actions 的 open、switch_out。
POST /activities {title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,publish:boolean,geo_lat,geo_lng,geo_radius_m,attendance_mode}，PATCH /activities/:id 同上 + version
  核验方式 attendance_mode ∈ code（6 位现场码，默认）| qr（动态二维码，15 秒轮换），两种方式互不通用。
  位置字段：geo_lat∈[-90,90]、geo_lng∈[-180,180]（WGS84，不能为 0,0）、geo_radius_m∈[30,500] 默认 150；草稿可暂不填，发布必填。
  发布后（published/in/out）仍可由发布者 PATCH 调整 attendance_mode / geo_lat / geo_lng / geo_radius_m / notes（保存即生效；切换方式立即作废旧码并写审计 activity_field_settings）；title/campus/place/task/standard/capacity/start_at/end_at/deadline 仍锁定（409 FIELD_LOCKED，field 指首个锁定字段）。closed/cancelled 不可修改（409 INVALID_STATE）。
  网页端“现场定位围栏”通过高德地图选点：底图与 POI 为 GCJ-02，前端换算为 WGS84 后写入上述字段；坐标与半径也可用校区预设或手动填写。
GET /maps/config（需登录）返回 {enabled,key,service_host:"/api/v1/_AMapService",coordinate_system:"gcj02",storage_system:"wgs84",provider:"amap",message}；key 仅为高德 JS API Key（浏览器加载地图 SDK），Web 服务 Key 与 JS API 安全密钥只留在服务端。LJT_AMAP_JS_KEY、LJT_AMAP_WEB_KEY、LJT_AMAP_SECURITY_CODE 三者缺一时 enabled:false，前端降级。
GET /_AMapService/*path（公开 GET）高德 JS API 2.0 服务代理：仅允许 /v3/、/v4/，剔除客户端 jscode 并由服务端注入 LJT_AMAP_SECURITY_CODE（/v4/map/styles 走 webapi.amap.com，其余走 restapi.amap.com）。
GET /maps/search?keywords=&city=莆田（需登录）服务端用 Web 服务 Key 代理高德 POI 搜索，返回 {items:[{id,name,address,district,city,province,lng,lat}],count,query,city,source:"amap"}（GCJ-02，最多 8 条；keywords 1–60 字）。
GET /maps/regeo?lng=&lat=（需登录）逆地理编码（输入 GCJ-02），返回 {address,lng,lat,source:"amap"}。
  地图错误：422 VALIDATION_ERROR；503 MAPS_UNAVAILABLE（未配置）/ MAPS_QUOTA（额度或并发受限）；502 MAPS_AUTH_ERROR（Key 鉴权失败）/ MAPS_UPSTREAM。响应不回显任何 Key。
POST /activities/:id/actions {action:"publish"|"cancel"|"open"|"switch_out"|"close",reason,version}
PUT /activities/:id/enrollment {active:boolean}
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
