# 使用 python-docx 生成参赛说明文档（PDF/DOCX 要求中的 DOCX）。
# 运行：python -I -X utf8 docs/build_docx.py
from pathlib import Path
from docx import Document
from docx.shared import Pt, Cm, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

ROOT = Path(__file__).resolve().parent.parent
OUT_DIR = ROOT / "交付材料"
OUT_DIR.mkdir(exist_ok=True)
OUT = OUT_DIR / "软实251－陈希－劳纪通——校园公益劳动数智协同平台.docx"

doc = Document()
sec = doc.sections[0]
sec.left_margin = sec.right_margin = Cm(2.2)
sec.top_margin = sec.bottom_margin = Cm(2.0)

style = doc.styles["Normal"]
style.font.name = "Microsoft YaHei"
style._element.rPr.rFonts.set(qn("w:eastAsia"), "Microsoft YaHei")
style.font.size = Pt(10.5)
style.paragraph_format.line_spacing = 1.35
style.paragraph_format.space_after = Pt(4)
for name, size, color in [("Heading 1", 15, "1E4B3B"), ("Heading 2", 12.5, "2B604C"), ("Heading 3", 11, "1B2621")]:
    st = doc.styles[name]
    st.font.name = "Microsoft YaHei"
    st._element.rPr.rFonts.set(qn("w:eastAsia"), "Microsoft YaHei")
    st.font.size = Pt(size)
    st.font.bold = True
    st.font.color.rgb = RGBColor.from_string(color)
    st.paragraph_format.space_before = Pt(12 if name == "Heading 1" else 8)
    st.paragraph_format.space_after = Pt(4)

BLUE = RGBColor(0x1E, 0x4B, 0x3B)
GREY = RGBColor(0x5F, 0x6B, 0x63)

def p(text, bold=False, color=None, size=None, align=None):
    par = doc.add_paragraph()
    run = par.add_run(text)
    run.bold = bold
    if color: run.font.color.rgb = color
    if size: run.font.size = Pt(size)
    if align == "center": par.alignment = WD_ALIGN_PARAGRAPH.CENTER
    return par

def bullet(text, bold_prefix=None):
    par = doc.add_paragraph(style="List Bullet")
    if bold_prefix:
        r = par.add_run(bold_prefix); r.bold = True
    par.add_run(text)
    return par

def shade(cell, hexcolor):
    tcPr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear"); shd.set(qn("w:color"), "auto"); shd.set(qn("w:fill"), hexcolor)
    tcPr.append(shd)

def table(headers, rows, widths=None):
    t = doc.add_table(rows=1, cols=len(headers))
    t.style = "Table Grid"
    t.alignment = WD_TABLE_ALIGNMENT.CENTER
    for i, h in enumerate(headers):
        c = t.rows[0].cells[i]; c.text = ""
        r = c.paragraphs[0].add_run(h); r.bold = True; r.font.size = Pt(9.5); r.font.color.rgb = RGBColor(0xFF,0xFF,0xFF)
        shade(c, "1E4B3B")
    for row in rows:
        cells = t.add_row().cells
        for i, v in enumerate(row):
            cells[i].text = ""
            r = cells[i].paragraphs[0].add_run(str(v)); r.font.size = Pt(9.5)
    if widths:
        for row in t.rows:
            for i, w in enumerate(widths):
                row.cells[i].width = Cm(w)
    doc.add_paragraph().paragraph_format.space_after = Pt(2)
    return t

def pic(name, caption, width=Cm(8.2)):
    path = ROOT / "docs" / "screenshots" / name
    if path.exists():
        doc.add_picture(str(path), width=width)
        doc.paragraphs[-1].alignment = WD_ALIGN_PARAGRAPH.CENTER
        cp = p(caption, color=GREY, size=8.5, align="center")
        cp.paragraph_format.space_after = Pt(8)

# ---------------- 封面 ----------------
for _ in range(3): doc.add_paragraph()
p("劳纪通", bold=True, size=30, color=BLUE, align="center")
p("校园公益劳动数智协同平台", bold=True, size=18, align="center")
p("参赛作品说明文档", color=GREY, size=13, align="center")
doc.add_paragraph()
p("莆田学院计算机与大数据学院 · 首届 AI+软件开发创新竞赛", size=12, align="center")
p("参赛团队：软实251 · 陈希（成员与分工以报名表为准）", size=11, align="center")
p("作品形态：网页端（带队人 / 学院审核人） + 微信小程序（学生）", size=11, align="center")
p("版本：2026-12-24 · 规则标识 DEMO-1（模拟演示规则）", size=10.5, color=GREY, align="center")
doc.add_page_break()

# ---------------- 1 摘要 ----------------
doc.add_heading("一、作品概述", level=1)
p("劳纪通是一套面向高校校园公益劳动的双端协同平台：网页端服务带队教师与学院审核人，微信小程序服务学生。三方围绕同一条劳动记录协作，把“报名—现场签到签退—带队核实任务与依据—学院认定时长与学分—更正复核—统计导出”完整打通。")
p("作品坚持“时长透明、过程可核查、纠错可追溯”：学生能看到自己每一场劳动为什么计入 120 分钟而不是 129 分钟；手机没电、忘记签退可以通过申请核对进入人工核实流程；学院审核人面对一个班 30 人中的 27 条正常记录可以批量认定，3 条异常逐条核实；当已授学分所依据的时长被更正时，系统自动把学分转入“待复核”，保留旧决定与完整处理历史。")
p("现场考勤同时引入定位围栏与多层防作弊：带队人为每个活动配置场地坐标与 30–500 米围栏半径，并可在内嵌的高德地图上搜索地点、点击地图或拖动图钉选点（底图 GCJ-02 与入库 WGS84 在边界换算，Web 服务 Key 仅在服务端代理中使用）；学生签到、签退各做一次 WGS84 现场定位，由服务端按 Haversine 距离与定位精度容差判定，结合设备摘要去重（同设备多账号 409）、跨校区瞬移识别（超 300 km/h 且超 1 km 拒绝）、异常拦截留痕与 60 秒限流。判定只展示距离、精度与结果，不向客户端回传原始经纬度，设备标识仅存 SHA-256 摘要；调研与行业对照见 research/geo-anticheat.md。")
p("双端界面采用“深薄荷绿 + 暖白”视觉体系：主按钮 #0B8A68 渐变白字（按压 #076c53），薄荷浅底承载信息条与标签，琥珀仅用于倒计时/提醒，红仅用于危险；卡片、输入框（1.5px 边框 + 聚焦描边与 3px 焦点环）和分隔线统一加深以提高对比度；系统字体栈（SF Pro / PingFang SC）配合宋体品牌字标。按 Apple HIG 明确容器职责：短确认用居中卡片（AppSheet 居中态）、富内容/选项用底部工作单、网页快速设置与认定预览用居中 modal sheet（固定标题/底栏、正文内部滚动）、网页长表单/名单/审核用侧边抽屉、投屏用全屏舞台；列表页取消底部刷新按钮，改为自动轮询 + 下拉刷新。学生端现场管理重做为活动详情模糊背景 + 居中独立白卡（二维码或现场码 + 剩余秒数 + 已签/未签高密度信息条 + 进度条），签到/签退页为全屏地图 + 居中白色小卡；加载态为抽芽动画 Sprout。界面同时按 UX Writer 方法完成全量文案减法，删除旁白、重复解释与实现术语（详见 docs/UI-20261223.md）。")
p("全系统采用报名表约定的技术栈：Go（Gin）+ PostgreSQL + Redis 后端，Vue 3 + Vite + Element Plus 网页端，uni-app（Vue 3）+ uni-ui 微信小程序。所有人物、活动、时间、时长与学分均为虚构演示数据，认定规则标记为 DEMO-1（学期满 480 分钟认定 0.50 学分），不代表任何学校的真实规定或成绩。", color=GREY)

# ---------------- 2 背景与问题 ----------------
doc.add_heading("二、选题背景与要解决的问题", level=1)
p("校园公益劳动的组织并不缺“一场活动”，真正容易产生争议的是活动结束后的四件事：现场考勤怎么防代签、劳动时长怎么算、漏记漏签怎么补、已经认定的学分发现错误后怎么改。调研（见 RESEARCH.md 与 research/geo-anticheat.md）显示，同类竞品主要覆盖活动发布、报名、签到与志愿时长汇总：到梦空间/ PU 口袋校园等以扫码或动态码考勤，志愿汇等同时使用 GPS 定位与签到码，钉钉/学习通类采用“地理围栏 + 定位精度 + 设备/网络异常标记”的组合；外校公开办法普遍把现场考勤与补录/核实分开处理。本作品参照这些公开做法，把定位验证放在服务端判定，并保留人工核实作为兜底。")
for b, t in [
    ("现场考勤难防代签：", "仅凭 6 位动态码或二维码，同学之间可以远程转发代签；纯客户端判断定位又容易被篡改；但一刀切拒绝所有异常又会误伤室内漂移与同学共用设备。需要服务端围栏 + 精度容差 + 设备/瞬移异常识别 + 异常留痕限流，并由带队人人工核对兜底。"),
    ("时长不透明：", "学生只看到结果数字，不知道计划外提前到场、延后离场、提前结束会怎样裁剪，也不知道“到场”不等于“完成”。"),
    ("异常处理粗糙：", "忘记签退、手机没电、缺少签到等情况容易被直接记 0 分，或者由人工口头补记，缺少可核实的依据与在途状态。"),
    ("批量审核费时：", "一个班 30 人里通常只有少数异常，逐条处理成本高；批量操作若不隔离异常或版本，可能误批、半批或覆盖他人修改。"),
    ("纠错没有闭环：", "已授学分后才发现时长有误时，直接覆盖旧值会丢失依据；不处理又会留下错误学分。"),
]:
    bullet(t, b)

# ---------------- 3 功能结构 ----------------
doc.add_heading("三、角色与功能结构", level=1)
table(["角色", "入口", "核心能力", "权限边界"], [
    ["学生", "微信小程序（uni-app）", "浏览活动（封面、日期、地点、名额、规则、现场核验方式与定位核验说明）；报名/取消；底栏居中「签到/签退」快捷入口（按活动方式输入 6 位现场码或扫码；动态二维码每 15 秒刷新）；全屏地图 + 居中白色小卡输入，含定位状态、可操作拦截面板与成功回执（距场地/精度/围栏/已同步我的劳动）；查看我的劳动（有效区间、扣减原因、处理历史、签到/签退定位距离与精度、可展开的定位拦截说明）；提交/补充核对申请与异议；查看学分状态", "仅本人数据；不可查看他人名单或精确场地坐标；不可自行修改原始考勤或认定结果"],
    ["带队人", "网页端（Vue 3 + Element Plus）", "新建/编辑草稿/发布/撤销活动；选择核验方式（6 位现场码 / 动态二维码）并配置现场定位围栏（高德地图搜索地点/点击/拖动选点、校区预设、使用当前定位、半径联动）；发布后/进行中通过「现场设置」居中卡片调整方式与范围（即时生效、切方式停旧码、写审计）；开场、切换签退、展示现场码/二维码投屏（模糊封面 + 左侧信息 + 右侧白卡，含定位提示、无姓名）、结束并核对；名单查看每人定位距离与拦截次数；确认任务完成；核实学生申请并填写实际区间与依据；发起更正核实", "仅本人活动；不可作最终认定；不可导出全院数据"],
    ["学院审核人", "网页端", "待认定/异常复核/已处理列表；批量认定正常件；逐条通过/退回/不予认定（记录抽屉展示签到/签退定位与拦截明细）；更正预览与确认；学分认定/撤销与复核；学期统计与 CSV 导出", "仅本院数据；不可跨院查询；不可处理自己负责的活动"],
], widths=[2.2, 3.2, 7.6, 4.2])

p("双端页面清单：", bold=True)
bullet("小程序：登录（品牌插画 + 演示账号卡）、活动广场（学时进度卡、待处理提示、搜索与筛选、封面卡片）、活动详情（事实卡、独立信息板块：劳动任务/完成标准/补充安排/考勤与认定、现场核验方式、定位规则弹层、单一底部主入口「输入现场码」或「扫码签到/签退」）、签到/签退（全屏地图 + 居中输码/扫码小卡、定位状态、可重试拦截面板、成功回执）、等待列表/居中空态（自动轮询 + 下拉刷新，无刷新按钮）、现场管理（活动背景 + 居中独立白卡）、个人信息（渐变页头 + 资料卡 + 学籍/账号分组）、申请核对（活动卡 + 三步流程 + 参与时段 + 情况说明 + 快捷填入 + 固定提交栏）、劳动记录（有效区间条、定位证据与拦截列表、处理历史）。")
bullet("网页端：品牌登录页（插画 + 角色卡片 + 账号登录）、工作台、活动管理、新建/编辑活动抽屉（分节表单、「现场核验与范围」：核验方式单选、内嵌高德地图搜索/点选/拖动/预设/当前定位、围栏半径与回填 WGS84、字段级校验与自动聚焦）、现场签到名单抽屉（单行统计条、现场核验/定位围栏、学生带队、现场设置）、现场设置居中卡片（方式单选 + 地图选点 + 半径快捷值 + 快捷中心，固定头尾）、全屏投屏舞台（模糊封面 + 高密度信息 + 白卡二维码/现场码）、劳动核实、认定审核（批量隔离、定位/拦截明细、居中预览卡片、更正）、学期统计与导出。")
pic("mini-home.png", "图 1  学生端活动广场：学期学时进度、待处理提示与带封面照片的活动卡片", Cm(6.6))
pic("mini-detail.png", "图 2  学生端活动详情：日期时间锚点、地点、名额与“报名与考勤时间”信息行", Cm(6.6))

# ---------------- 4 业务流程与口径 ----------------
doc.add_heading("四、核心业务流程与计算口径", level=1)
doc.add_heading("4.1 一条记录的生命周期", level=2)
p("报名（活动 published 且在截止前）→ 开场（in）→ 带队人切换签退（out）→ 结束并核对（closed，生成每名有效报名者一条记录）。记录状态随处理推进：待完成 active → 待核实 exception / 待认定 ready → 学生申请 submitted → 核实待审 verified → 已认定 approved 或 不予认定 rejected；退回补充 returned 可再次提交并复用同一核对单号。")
doc.add_heading("4.2 有效时长与学分（DEMO-1 模拟规则）", level=2)
for b, t in [
    ("统一时钟：", "全部按服务器时间与 Asia/Shanghai 计算，保留秒，逐场计算后向下取整到分钟，不跨场拼凑零碎秒数。"),
    ("有效区间：", "取原始扫码或人工核实区间，起点取“区间起点与计划开始较晚者”，终点取“区间终点、计划结束、提前结束时刻中最早者”。"),
    ("有效分钟：", "max(0, floor((终点 − 起点) 的秒差 / 60))；缺端、非正区间、未完成或与本人已有有效时段重叠均转入待核实，不能直接入账。"),
    ("算例：", "计划 14:00–16:00，13:55 签到、16:04 签退 → 120 分钟（提前 5 分钟与延后 4 分钟不计）；14:07:30–15:52:15 → 104 分钟；提前至 15:20 结束且 14:00 签到 → 80 分钟；缺签退经带队核实 15:45 → 105 分钟。"),
    ("学期与学分：", "学期累计只汇总本人该学期每条记录的当前有效版本；满 480 分钟由学院审核人确认认定 0.50 学分，单学期最多一次；存在未决更正或未决异常时暂停新授分。"),
    ("更正与复核：", "已生效认定被更正时，按“新版本替代旧版本”处理并保留旧决定；若更正使该生不再达标，学分转为“待复核（pending）”并在复核后撤销（revoked），绝不直接覆写历史。"),
]:
    bullet(t, b)

# ---------------- 5 技术方案 ----------------
doc.add_heading("五、技术方案与实现", level=1)
doc.add_heading("5.1 总体架构", level=2)
p("单仓库、单 Gin 服务、一个 PostgreSQL 数据库、一个 Redis 实例。网页端与小程序直接访问同一套 /api/v1 接口；接口契约见 contracts/api.md，服务端实现说明见 server/README.md。")
table(["层", "技术与版本", "关键实现"], [
    ["后端", "Go 1.27.5 / Gin 1.12.0 / pgx v5.13.0 / go-redis v9.24.1 / golang.org/x/crypto", "三角色鉴权（scrypt 口令散列 + 会话令牌）；活动/报名/考勤/核对单/认定/学分/报表分模块；幂等键 request_keys；审计与处理历史只追加；固定顺序加锁（学生学期行→记录行）防死锁与竞态；Redis 存动态码轮次、错码锁定与限流"],
    ["数据库", "PostgreSQL 17.12", "users / terms / rules / activities / enrollments / attendance_events / records / decisions / cases / case_events / credit_decisions / audit_logs / request_keys 等；唯一约束保证同场同阶段考勤唯一、同记录同版本决定唯一、同学生学期仅一个当前学分决定"],
    ["缓存", "Redis 8.12.2", "当前轮次按活动+阶段存储 {round_id,code,expires_at,mode,qr_token}：6 位现场码 60 秒轮换、动态二维码 15 秒轮换，同轮复用、换阶段/换方式/关场即失效；失败计数 5 次锁 60 秒；Redis 故障时仅取码/考勤写入返回 503"],
    ["网页端", "Vue 3.5 / Vite 6.4.6 / Element Plus 2.14.10 / lucide-vue-next 0.468.0 / qrcode 1.5.4 / dayjs 1.11.23；高德 JS API 2.0（安全密钥经 /_AMapService 服务端代理）", "按需引入组件；统一 store（会话、/state 轮询、24 小时制格式、封面映射）；工作台/活动/现场/核实/审核/统计页面；1440/1280 响应式；深薄荷绿主题、加深边框与居中 modal sheet/抽屉分工；底图与选点、搜索/逆地理编码由 Go 服务端代理，地图不可用时自动降级"],
    ["小程序", "uni-app 3.0.0-5030920261208001（Vue 3.4.21）/ uni-ui 1.5.12 / qrcode-generator 1.4.4", "同一份源码构建 mp-weixin（约 1.4 MB，保留真实演示 AppID 与 libVersion 3.17.4）与 H5（约 1.7 MB）；学生端 8 个页面；请求走统一 service（401 自动回登录、写后回读 /state）；底栏快捷入口按活动方式进入输码/扫码；AppSheet 统一底部工作单与居中确认；Sprout 加载动画"],
], widths=[1.8, 5.6, 9.8])

doc.add_heading("5.2 一致性与边界处理", level=2)
for t in [
    "报名与退出：锁学生行再锁活动行，校验名额、时段冲突（左闭右开）、截止与学院；并发抢最后一席只有一个事务成功，其余返回 409 FULL。",
    "核验方式分离与动态二维码：activities.attendance_mode ∈ code|qr；POST /rounds 只下发对应凭证（code 模式 6 位码 60 秒轮换，qr 模式 ljt|qr|2|活动|in/out|轮次|令牌 15 秒轮换，24 字节 crypto/rand 令牌）；Post /attendance 严格匹配 method（qr 只允许 scan、code 只允许 manual），否则 409 METHOD_MISMATCH；伪造/错场/错阶段 422 QR_INVALID 计失败，旧轮次有效令牌 422 EXPIRED_CODE 不罚；新轮次、切换阶段、结场、切换方式均立即停用旧轮次。",
    "考勤：同一报名同一阶段唯一事件（唯一索引兜底）；跨活动、跨阶段、过期码、未报名、逆序操作、重放全部拒绝；成功事件只追加、不存原始动态码。",
    "定位与设备（先判定、后写事件）：坐标须为合法 WGS84 且活动已配置围栏；定位精度 accuracy 须在 1–80 米内（否则 422 GEO_ACCURACY_LOW），容差 tol = min(accuracy/2, 20, radius/2)，允许 radius + tol，超出返回 422 GEO_OUT_OF_RANGE 并附距离/半径/容差；缺定位 422 GEO_REQUIRED。设备标识头 X-Device-Id 须为 8–64 位 [A-Za-z0-9_-]，只存 sha256('ljt-device-v1|' + raw) 摘要；该摘要已被其他学生在本活动成功考勤则 409 DEVICE_SHARED；同一学生上一条有效位置事件与本次距离 > 1000 米且平均速度 > 300 km/h 判 422 GEO_TELEPORT（间隔取服务器时间）。",
    "拦截留痕与限流：任何定位/设备/瞬移拒绝都不写 attendance_events、不入有效时长，只写入独立表 geo_rejections（活动、学生、记录、时间、类型、结果、距离、精度、半径、设备摘要、请求号）；Redis 按学生+活动计数，10 分钟内连续 8 次被拦截后锁定 60 秒返回 429 TOO_MANY_REQUESTS；失败计数在成功考勤后清除，错码先于定位判定且不计入定位拦截。",
    "定位隐私：签到、签退各做一次现场定位；成功事件保存 lat/lng/accuracy_m/distance_m/radius_m/geo_status='ok'/device_id(摘要)；/state 的 geo_in/geo_out 只返回 status、distance_m、accuracy_m、radius_m，不返回原始经纬度或设备摘要；学生端活动数据不含 geo_lat/geo_lng 精确坐标，仅显示半径；投屏不含姓名；重复提交同已签阶段返回 already 与原回执，不重复写事件。",
    "版本与批量：所有写接口校验版本；批量认定任何一行版本过期或混入异常则整批 409 回滚，不产生半批结果。",
    "导出：同一快照下“班级汇总有效分钟 = 个人有效分钟之和 = 活动明细当前版本分钟之和”；CSV 以 UTF-8 BOM 输出，文本字段防公式注入（=、+、-、@ 前缀转义）。",
    "降级：Redis 不可用时动态码停发并返回 CODE_SERVICE_UNAVAILABLE，已有记录与决定可读；Redis 恢复后重新开码，旧码不会被凭客户端时间追写。",
]:
    bullet(t)

doc.add_heading("5.3 定位验证与防作弊设计（参考行业公开做法）", level=2)
p("调研报告 research/geo-anticheat.md 对照了主流签到/志愿类产品的公开做法：扫码/动态码考勤（到梦空间、PU 口袋校园）、GPS 定位 + 签到码（志愿汇等）、地理围栏 + 精度/设备异常检测（钉钉考勤、学习通等）以及移动端定位安全约束（WGS84/GCJ-02 坐标系差异、getLocation 需用户授权并在小程序隐私协议中声明、H5 仅在 HTTPS/安全上下文可用）。本项目在网页端引入高德地图仅用于选点与展示（JS Key 只加载底图，搜索/逆地理编码走服务端 Web 服务 Key 代理，密钥不下发、不入库），定位判定始终由“服务端围栏 + 多层信号 + 异常留痕 + 人工兜底”完成，网页端与小程序共用同一接口契约。")
for b, t in [
    ("活动围栏配置、发布后现场设置与审计：", "activities 表新增 attendance_mode（code|qr，默认 code）、geo_lat、geo_lng（WGS84，可空仅草稿）、geo_radius_m（默认 150，30–500 米）；发布时必填坐标且不得为 0,0 并校验范围；发布后（published/in/out）发布者仍可通过 PATCH /activities/:id 或网页「现场设置」调整核验方式与签到范围（保存即生效、切方式立即停旧码并写审计 activity_field_settings），而 title/campus/place/task/standard/capacity/时间等履约字段仍 409 FIELD_LOCKED，closed/cancelled 不可改。编辑抽屉内嵌高德地图（GCJ-02）：搜索地点（450ms 防抖）、点击地图或拖动图钉选点、逆解析回显、紫霄/学园演示坐标、半径下拉及使用当前定位；选点结果经标准公式与 8 次迭代反算回填 WGS84，围栏圆按真实米制半径联动；JS API 安全密钥经服务端 /_AMapService 代理注入，搜索/逆地理编码走服务端 Web 服务 Key，任一缺失自动降级。"),
    ("签到与签退双校验：", "POST /activities/:id/attendance 新增 lat、lng、accuracy（可空指针以便区分“缺定位”与坐标 0,0）与 X-Device-Id 请求头；校验顺序为角色→输入→阶段/窗口→错码锁→动态码→报名→重复同阶段返回原回执→签退须先签到→定位/设备防作弊→写事件；签到、签退各自独立定位，写入事件表并展示距离/精度。"),
    ("四类拒绝：", "缺少定位参数（GEO_REQUIRED）；坐标非法或精度超范围（精度 0.5 米或 120 米均为 GEO_ACCURACY_LOW）；超出围栏容差（GEO_OUT_OF_RANGE，精度容差上限 20 米且不超过半径一半，既照顾室内漂移又不放大代签范围）；同设备多账号（DEVICE_SHARED）、缺/非法设备标识（DEVICE_REQUIRED）、跨校区瞬移（GEO_TELEPORT）与连续拦截限流（429 TOO_MANY_REQUESTS）。所有拒绝返回中文原因与距离/半径等可解释字段，不写考勤事件与历史。"),
    ("八类拦截码与状态码：", "422：GEO_REQUIRED、GEO_INVALID、GEO_ACCURACY_LOW、GEO_OUT_OF_RANGE、DEVICE_REQUIRED、GEO_TELEPORT；409：DEVICE_SHARED、GEO_NOT_CONFIGURED；429：TOO_MANY_REQUESTS。错误码常量集中在 server/internal/app/geo.go，前端双端按错误码展示原因（如“超出签到范围”“定位精度不足”“设备标识无效”），并允许学生到场重试或联系带队人走申请核对人工核实。"),
    ("种子与演示：", "为 20 余个种子场地配置紫霄/学园校区演示坐标（OSM 近似位置，仅作演示偏移，已在 IMAGE_SOURCES.md 署名）；种子考勤事件带确定性距离/精度/设备摘要；A-C01 种入 1 条距场地 642.5 米的越界拦截，便于在审核抽屉与记录页直接看到拦截明细；A-LIVE1 实时演示场次在服务端写入时同样带围栏与考勤证据。"),
    ("残余风险与边界：", "定位由客户端设备上报，高德地图仅用于网页端选点展示而不参与判定，无法在无原生加固的纯 Web 与小程序环境中完全阻止系统级虚拟定位、越狱/Root 或抓包伪造；小程序线上 getLocation 需在隐私协议中声明并配置业务域名，真机权限拒绝、弱网/切后台场景未在本机实测；设备标识为本地生成，不等同于硬件指纹。因此定位只作为“提高代签成本 + 留下可核查证据”的一层，最终以带队人现场管理与人工核实兜底。"),
]:
    bullet(t, b)

doc.add_heading("5.4 代码与目录", level=2)
p("server/（后端 Go 源码、测试与 server/README.md）、web/（网页端）、mini/（小程序与 H5 共用源码）、qa/（双端验收与巡检脚本）、deploy/（本机环境与启动/停止/重置脚本）、contracts/、docs/。各目录职责见根目录 README.md。")

# ---------------- 6 运行与测试 ----------------
doc.add_heading("六、运行部署与测试验证", level=1)
doc.add_heading("6.1 启动与账号", level=2)
p("本机 Windows 演示：双击“启动劳纪通.cmd”或运行 deploy\\start.ps1，自动启动 PostgreSQL、Redis、API（127.0.0.1:18080）、网页端（http://127.0.0.1:5186/）与学生端 H5（http://127.0.0.1:5187/）。微信开发者工具导入 mini/dist/build/mp-weixin。演示账号统一密码 demo123：网页端“带队人 / 学院审核人”，小程序“学生甲 / 学生乙”。录制或演示前可运行 deploy/reset-demo.ps1 -Yes 重置演示库为干净种子。")
doc.add_heading("6.2 自动化测试结果（2026-12-24 下午最终回归实测）", level=2)
table(["范围", "结果", "证据"], [
    ["Go 单测 + 真实 PG/Redis 集成测试（29 个测试，含核验方式分离、二维码防重放、地图安全密钥代理、导出混合来源）", "29/29 通过（9.928 秒），go vet 无告警", "output/acceptance/go-test.log"],
    ["双端链路 · 缺签退核对→授分→更正→复核", "通过：375→480 eligible→granted→465 pending→revoked；导出对账 822 分钟", "output/acceptance/qa-flow-case.log"],
    ["双端链路 · 新建短场次→报名→签到（带现场定位）→签退→结场→批量认定", "通过：真实等待约 127 秒，最终记录计入 1 分钟", "output/acceptance/qa-flow-life.log"],
    ["现场核验方式分离与动态二维码（attendance / leader）", "通过：现场码单入口签到→发布者切动态二维码并切换签退→异场二维码拦截→当前动态二维码签退；现场码只显 6 位码、二维码只显图且 ttl=15 秒轮换、切签退重签、撤回授权清码", "qa/attendance.mjs、qa/leader.mjs"],
    ["定位验证与防作弊专项（全新 QA 库，geo-checks）", "通过：发布后现场范围/方式可调且履约字段锁定、学生端坐标隐藏；容差 154 米通过/160 米拒绝、越界/低精度/缺设备/同设备多账号/8.3 公里瞬移/连续拦截 429；高德地图选点与安全代理、名单定位列、投屏「输入现场码签到 · 须在场地 150 米内定位」、审核拦截明细、H5 远端拦截→签到回执（25 米 ±12 米）→记录页证据", "output/acceptance/qa-geo-checks.log；docs/screenshots/web-editor-geo.png 等"],
    ["30 人批量隔离（A-C01）与空班/零记录统计", "通过：27 正常 3240 分钟，3 异常不入账；混批/旧版整批 409", "output/acceptance/qa-batch.log"],
    ["并发一致性（50 人抢 1 席、时段冲突、幂等、越权、撤销回读）", "通过", "qa/consistency.mjs"],
    ["增强项回归（字段级校验与聚焦、已认定记录发起更正）", "通过：7 项必填错误定位并聚焦“活动名称”；核实保留旧值，预览 120→110、学期 465→455", "qa/extra-checks.mjs"],
    ["版式巡检与弹层量测（ui-polish / layout / 居中卡片实测）", "通过：1440/1280/390/320/430 无溢出；现场设置 1280×768 top=28/bottom=740、1440×900 top=94/bottom=806 不裁切；认定预览 h=483 居中", "output/acceptance/qa-ui-polish.log、qa-layout.log"],
    ["弱网与断网回执恢复（recovery，Chromium + WebKit）", "通过：提交前断网不写入；已写入但回执丢失后回读 /state 恢复带服务端时间的回执（writes=in,in,out）；不自动重发；跨标签换号隔离", "output/acceptance/qa-recovery-chromium.log、qa-recovery-webkit.log"],
    ["键盘可访问性、弹窗关闭与横屏放大（keyboard，Chromium + WebKit）", "通过：Tab/Shift+Tab 焦点循环、Esc、取消后焦点归位、返回上一页自动收起弹层；568×320 字号 1.35× 按钮不裁切", "output/acceptance/qa-keyboard.log"],
    ["人数口径、零到场与导出时间来源（leader / zero-arrivals / flow case）", "通过：4 报名 3 签到 1 签退 → 已签退 1/3、未签退 2；零到场 0/0、导出 1 条 0 分钟；混合方式导出按原始事件标注", "output/acceptance/qa-leader.log、qa-zero-arrivals.log、qa-flow-case.log"],
    ["封版包干净解压重建（T44）", "通过：空目录 npm ci ×2、web 与 mini（H5 + mp-weixin）构建、go vet/build/test 全部通过", "docs/pack_zip.py；.tools/logs/fresh-*.log（本机）"],
], widths=[6.3, 5.8, 5.1])
p("验收用例 T01–T45 的执行状态：30 条已通过、11 条部分通过（受真机/弱网/真实 Redis 进程/读屏/另一台干净电脑等条件限制）、3 条未实测（公网 HTTPS+真机、3 名独立试用者、真人审核计时）、1 条部分完成（视频录制与正式提交待完成）。本轮新增 T37（核验方式分离与动态二维码防重放）、T38（发布者现场设置与范围管理）、T39（文案审查与弹层规范）、T40（弱网与断网回执恢复）、T41（键盘可访问性、弹窗关闭与横屏放大）、T42（报表时间来源与考勤历史一致）、T43（人数口径与零到场）、T44（封版包干净解压重建）、T45（小程序端启动加载、加载动画与底栏入口）；其中 T40、T41、T45 因真机与读屏未测记为部分通过，其余已通过；未实测项不冒充通过，逐条实测值与证据见 ACCEPTANCE.csv 与 docs/VERIFICATION.md。")
pic("web-host-dashboard.png", "图 3  网页端工作台（带队人）：进行中活动、含封面的活动列表、日历与待核实列表", Cm(12.3))
pic("web-host-projector.png", "图 4  现场签到投屏：仅显示场次、二维码、6 位短码与倒计时，不含学生姓名", Cm(11.2))
pic("web-audit-preview.png", "图 5  认定预览：提交前展示单场分钟、学期累计、学分状态与记录状态的前后值", Cm(12.3))
pic("web-audit-stats.png", "图 6  学期统计：班级汇总（含空班“—”与合计）、学生明细、活动统计，直接读取同一报表接口", Cm(12.3))
pic("web-editor-geo.png", "图 7  新建活动抽屉“现场定位围栏”分区：高德地图选点与地点搜索、WGS84 坐标回填、围栏半径与校区预设", Cm(12.3))
pic("web-review-geo.png", "图 8  认定审核记录抽屉：并列展示签到定位/签退定位与“定位拦截 共 1 次”明细（种子数据 U-C29 约 643 米）", Cm(12.3))
pic("mini-geo-blocked.png", "图 9  学生端定位超出围栏时的可操作拦截面板（重新定位并签到 / 人工核对说明；H5 浏览器定位注入实测：约 400 米）", Cm(5.4))
pic("mini-geo-record.png", "图 10  学生端劳动记录：签到定位/签退定位距离与精度、定位拦截说明（不处罚、不影响已采集时长）", Cm(5.4))
pic("web-host-roster.png", "图 11  现场签到名单（最终主题）：四项实时计数、150 米定位围栏与 WGS84 中心、签到/签退距离列", Cm(12.3))
pic("mini-field-code.png", "图 12  学生端现场管理（6 位现场码）：活动详情模糊背景 + 居中独立白卡，剩余秒数/已签/未签高密度信息条", Cm(5.2))
pic("mini-field-qr.png", "图 13  学生端现场管理（动态二维码）：每 15 秒自动刷新，白卡内二维码、倒计时与切换签退按钮", Cm(5.2))
pic("web-field-settings.png", "图 14  网页端“现场设置”居中独立卡片：核验方式单选 + 签到范围地图选点，标题与底栏固定、内容不裁切", Cm(12.3))
pic("mini-profile.png", "图 15  学生端个人信息：渐变页头、资料主卡、学籍/账号分组与隐私说明", Cm(5.2))

# ---------------- 7 外部资源与许可 ----------------
doc.add_heading("七、实际使用的外部资源与许可", level=1)
p("（1）界面演示封面：10 张活动封面来自 Wikimedia Commons 的公开照片（CC BY 2.0 / CC BY-SA 3.0 / CC BY-SA 4.0），按 3:2 裁剪压缩后仅作演示占位，并非莆田学院实景；已按许可要求署名并注明许可。逐张对应关系、作者与来源链接见 docs/IMAGE_SOURCES.md。校园插画由 AI 图像工具生成，无第三方版权素材；作品标志为自绘松墨绿渐变 SVG（白叶与金色圆点）。配色参考公开设计分析（Airbnb 单一强调色克制使用、Linear 近无彩色 + 单一 accent），字体仅用系统字体栈与系统宋体，不下载第三方字体。")
p("（2）第三方软件依赖：Vue 3、Element Plus、Vite、dayjs、lucide-vue-next、qrcode、uni-app、uni-ui（1.5.12，随包许可为 Apache-2.0）、Gin、pgx、go-redis、golang.org/x/crypto 等；许可原文存于 docs/licenses/。所有依赖仅以包管理器正常安装引用，未复制或修改其源码。")
p("（3）调研与设计参考：调研阶段阅读了到梦空间、志愿汇、i 志愿、志愿北京、中国志愿服务协同平台等公开产品介绍，以及莆田学院第二课堂成绩单制度、部分高校劳动教育/志愿时长认定办法与开源项目（KU Volunteer、志愿时长管理系统、Engelsystem、gin-vue-admin 等）；开源项目仅作架构或思路参照，未复制代码。详细来源与边界见 RESEARCH.md 与 research/ 目录。")
p("（4）定位与防作弊调研参考：research/geo-anticheat.md 记录了到梦空间/ PU 口袋校园（动态码/扫码考勤）、志愿汇与志愿北京（GPS 定位签到）、钉钉考勤与学习通（地理围栏 + 定位异常/设备风控）、微信小程序定位接口公开文档（getLocation、scope.userLocation、隐私保护指引与 requiredPrivateInfos 声明）等行业做法的公开来源链接；以及 OpenStreetMap（ODbL）用于确认紫霄校区与学园校区的演示近似坐标（已在 docs/IMAGE_SOURCES.md 署名）；高德开放平台 JS API 2.0 与 Web 服务 REST 用于网页端选点底图、地点搜索与逆地理编码（GCJ-02，底图与 POI 数据版权归高德所有；Key 为团队自有项目的本机私有配置，不入仓库与交付包，缺失时自动降级）。本项目仅参考公开产品机制与接口规范，未抓取任何平台私有接口或用户数据。")
p("（5）AI 辅助工具：本项目使用 AI 编程助手参与调研、原型、编码、测试与文档整理；所有代码均经实际编译、测试与双端操作验证，未虚构运行结果。")

# ---------------- 8 创新点 ----------------
doc.add_heading("八、创新点与实用价值", level=1)
for b, t in [
    ("时长透明计算：", "用“有效区间条 + 计划时段 + 扣减原因”代替只显示一个数字，学生一眼能看到提前到场、延后离场、提前结束分别扣了多少分钟。"),
    ("异常补录与申诉闭环：", "缺签到/缺签退/零分钟/未完成自动隔离并保留原因；学生只提交线索与估计时段，带队人核实并填写依据，学院审核人最终认定；原始事件始终保留“未采集”，不覆盖原始考勤。"),
    ("批量审核的异常隔离与版本一致性：", "30 人样本中 27 条正常可一键批量认定、3 条异常自动排除；混入异常或任一记录版本过期时整批拒绝，避免半批写入或引用过期依据。"),
    ("已授学分的动态复核：", "更正时长前先预览单场与学期前后值及学分状态；确认后自动触发待复核，撤销或重新确认都追加新决定、保留旧版本与依据，解决“改时长就悄悄改学分”的不可追溯问题。"),
    ("按剩余时长筛选可补足活动：", "学生端“可补足”筛选只列出可报名、无时段冲突且计划时长不少于当前差额的活动，把“还差 105 分钟”直接转化为下一步行动（无单场满足时退回全部可报名列表）。"),
    ("现场定位验证与多层防作弊：", "在通用动态码/二维码之外，服务端按 WGS84 围栏 + 精度容差判定签到与签退，叠加设备摘要防同设备多账号、跨校区瞬移检测、异常留痕与连续拦截 60 秒限流；拒绝路径零考勤事件、错码不误计拦截，隐私上仅存设备摘要且不回传原始坐标。与同类“只扫一个码”的做法相比，代签成本更高，同时用精度容差（上限 20 米）和人工核实避免误伤。"),
    ("可落地的组织者选点与双端体验：", "带队人不再手填经纬度，而是用高德地图搜索真实地点或点图钉选点，编辑器自动在 WGS84 与 GCJ-02 间换算并以真实米制围栏圆预览；学生端底栏居中「扫码」一键拉起相机、解析现场码直达自动定位签到，拦截面板给出可执行下一步，成功回执与记录页证据前后一致；Apple 风格圆角按钮与底部弹层让整条链路在手机上更接近成熟产品。"),
]:
    bullet(t, b)

# ---------------- 9 已知不足 ----------------
doc.add_heading("九、已知不足与后续工作", level=1)
for t in [
    "规则与数据边界：DEMO-1 规则（480 分钟 / 0.50 学分）与全部人名、活动、记录均为演示设定，未接入学校统一身份认证、教务系统与正式学分库；未检索到莆田学院公益劳动专项学分公开原文，正式使用前须由工作组确认规则。",
    "真机与公网：已完成本机浏览器自动化、H5 相机解码等价验证（现场码输入与动态二维码扫码）；微信开发者工具（游客模式）运行核对为 2026-12-23 历史构建结果，2026-12-24 最终文案与样式构建仅验证编译、配置与产物体积，未重新连接开发者工具；真机相机扫码取景、getLocation 精度分布、业务域名校验、体验成员权限、高德配额/断网降级与公网 HTTPS 部署需在正式环境补测。",
    "未实测项：真实弱网/切后台恢复、真实 Redis 进程故障演练、3 名独立同学试用计时、审核效率对照、跨机干净复现、真机微信 getLocation 权限拒绝/室内漂移与虚拟定位对抗演练，以及 5 分钟演示视频与正式提交回执。",
    "定位验证的边界：当前为“服务端围栏 + 设备摘要 + 瞬移检测 + 留痕限流”的轻量方案，高德地图只用于选点展示、不参与判定；客户端上报的定位仍可能被系统级虚拟定位或抓包伪造，设备标识为本地生成非硬件指纹；演示坐标为 OSM 近似偏移，正式部署须按学校坐标系实测配置并补全小程序隐私协议、业务域名与 HTTPS。",
    "功能扩展：候补递补、跨校区/多学院配置、消息订阅提醒、导出签名与归档等暂未纳入首版（PRD 中列为后续或 P1）。",
]:
    bullet(t)

# ---------------- 10 附录 ----------------
doc.add_heading("十、附录：材料清单", level=1)
table(["材料", "位置/说明"], [
    ["运行说明与交付清单", "README.md"],
    ["产品需求 / 实施计划 / 调研与依据 / 范围确认", "PRD.md / PLAN.md / RESEARCH.md / SCOPE.md"],
    ["定位验证与防作弊调研报告", "research/geo-anticheat.md"],
    ["接口契约 / 服务端说明", "contracts/api.md / server/README.md"],
    ["验收用例（含实测值与证据）", "ACCEPTANCE.csv"],
    ["验证记录 / 界面与文案审查 / 演示脚本 / 素材来源与许可", "docs/VERIFICATION.md / docs/UI-20261223.md / docs/DEMO_SCRIPT.md / docs/IMAGE_SOURCES.md / docs/licenses/"],
    ["最终截图", "docs/screenshots/（学生端 H5、微信工具模拟器、网页端主题与定位/地图专项截图）"],
    ["测试日志", "output/acceptance/（Go 测试与双端 QA 脚本日志）"],
    ["可运行代码", "server/、web/、mini/、qa/、deploy/"],
], widths=[7.5, 9.7])

from docx.shared import RGBColor as _RGB

doc.save(OUT)
print("saved", OUT, OUT.stat().st_size)
