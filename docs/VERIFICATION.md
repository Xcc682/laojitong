# 验证记录（2026-12-24 第二轮回归；含 2026-12-23 首轮记录）

2026 年 12 月 24 日界面复核　[下一版 PRD](PRD-20261224.md) · [下一步计划](PLAN-20261224.md) · [实屏对照与测试边界](UI-20261224.md)

本文件记录实际执行过的验证、其结果与未验证项。逐条验收状态见 [../ACCEPTANCE.csv](../ACCEPTANCE.csv)；原始日志在 `output/acceptance/`，最终截图在 `docs/screenshots/`。

> 以下 §1–§6 保留 2026-12-23 首轮记录。最新结果见 §0（含 §0.6 模拟器复测、§0.7 动效回归、§0.8 手机机型触控复核和 §0.9 首页错位复测）与 `ACCEPTANCE.csv`（T01–T49）。

## 0. 2026-12-24 第二轮回归（最新）

时间：2026-12-24 01:00–01:45（Asia/Shanghai）；环境：Windows 11、Go 1.27.5、PostgreSQL 17.12、Redis 8.12.2、Node v24.14.1、Playwright 1.66 + Chrome（headless）。本轮改动：现场核验方式严格分离（`code` 6 位现场码 / `qr` 15 秒动态二维码）、发布后现场设置（方式/范围可调 + 审计）、现场管理居中独立卡片、签到等待/空态重做、深薄荷绿与对比度统一、网页弹窗/抽屉按 Apple HIG 归位（现场设置与认定预览居中卡片）、UX Writer 全量文案减法。

### 0.1 构建与运行

- 后端：`go vet ./...` 退出码 0、无输出；`go test ./internal/app -count=1 -v` → **28/28 通过**，`ok laojitong/internal/app 9.420s`（日志 `output/acceptance/go-test.log`）。本轮新增 `TestAMapServiceProxyInjectsJSCode`、`TestAttendanceModesSeparateAndQRCodeAntiReplay`、`TestStudentFieldLeader`；更新发布后现场设置/半径 260→300/审计/关场拒绝修改与旧码重放断言。
- `cd web && npm run build`：通过（`dist/assets` JS 合计约 693 KiB、CSS 约 202 KiB）。
- `cd mini && npm run build:h5`、`npm run build`：通过；`mp-weixin` 约 1.4 MB、`h5` 约 1.7 MB；`dist/build/mp-weixin/project.config.json` 保留 `libVersion: "3.17.4"` 与 `appid: wxa117629e3480e0db`。
- 演示服务：`deploy/reset-demo.ps1 -Yes` 重建 `laoji` 为干净种子并重启 18080（`server/bin/laoji-api.exe` 已重建，同步至 `.tools/run/laoji.exe`）；`GET /maps/config`（host）返回 `enabled:true, provider:"amap", service_host:"/api/v1/_AMapService"`，不包含 Web 服务 Key 与安全密钥；浏览器实测网页编辑器地图加载（`.geoMapCanvas canvas` 存在），`/api/v1/_AMapService/v3/log/init` 经代理返回 `{"status":"1","info":"OK"}`，瓦片正常加载；A-LIVE1 为 `in`、`attendance_mode:"code"`。

### 0.2 自动化验收（每次重启 19280 指向全新 `laoji_qa_<RunId>` 独立库）

| 脚本 | 结果 | 关键实测 |
|---|---|---|
| `qa/attendance.mjs` | 通过 | 现场码单入口（无扫码按钮）→ 错码不写考勤 → 正确 6 位码签到成功回执 → 发布者切 `qr` 并开启签退 → QR 模式无输入框 → 异场二维码拦截 → 当前轮次动态二维码签退成功 → 切回 `code` 后底栏进入空态；`writes=['manual','manual','scan']`，0 pageerror。 |
| `qa/leader.mjs` | 通过 | 指定 stu2 带队 → 现场码只显 `.digits` 且等于接口 `code`、无 `.qr` → 发布者切 `qr` 只显 `.qr img`、无 `.digits`、`ttl_seconds===15`、等待倒计时过期后图像变化 → 切换签退重签 → 撤回授权清码并显示「本场带队已结束或授权已取消」。 |
| `qa/flow.mjs case` | 通过 | 对账 480 eligible → 480 granted → 465 pending → 465 revoked；历史 10，导出对账。 |
| `qa/flow.mjs life` | 通过 | 新建短场次真实等待约 127 秒：签到 → 切换签退 → 签退 → 结场确认 → 批量认定，最终计入 1 分钟。 |
| `qa/batch.mjs` | 通过 | 混批与旧版本整批 409；组 C 27 正常 3240 分钟、3 异常不入账；T16/T17/T21 通过。 |
| `qa/consistency.mjs` | 通过 | 50 并发 1 成功其余 409 FULL；相邻可报/交叠拒绝；幂等；越权隔离；撤销回读。 |
| `qa/extra-checks.mjs` | 通过 | 空表单 7 项字段级错误并聚焦「活动名称」；已认定记录更正入口；verify 保留旧值，预览 120→110、学期 465→455。 |
| `qa/geo-checks.mjs` | 通过 | A：发布后现场设置可调（geo 字段递增修改并回读）且 title 仍 `409 FIELD_LOCKED`、学生端坐标隐藏；B1–B4：容差 154 米通过/160 米拒绝、越界/低精度/缺设备/同设备多账号/8.3 公里瞬移/连续 8 次拦截 429；C1–C3：高德地图搜索与点击选点、名单定位列与投屏「输入现场码签到 · 须在场地 150 米内定位」、审核拦截明细、H5 远端拦截→现场签到成功回执（`.passCard` 含「定位核验通过 · 距场地 N 米」「已同步到「我的劳动」」）→记录页定位与拦截证据；日志 `output/acceptance/qa-geo-checks.log`。 |
| `qa/ui-polish.mjs` | 通过 | 1280 网页双角色登录与统计、390/320/430 手机角色、个人页（含 stu2）、草稿恢复、切换账号居中弹窗、搜索空态重置；无横向溢出、0 pageerror；日志 `output/acceptance/qa-ui-polish.log`。 |
| `qa/layout.mjs` | 通过 | 1440/1280/390 三视口无溢出、无 pageerror；日志 `output/acceptance/qa-layout.log`。 |

### 0.3 布局与弹窗量测

- 现场设置（居中卡片，`align-center` + `.fieldSettingsDialog`）：1280×768 → `top=28, bottom=740, h=711, footer.bottom=740, scrollable=false`；1440×900 → `top=94, bottom=806, h=711, scrollable=false`；取消/保存按钮均完整可见。
- 认定预览 `pvDialog`：1440×900 → `top=209, bottom=691, h=483, left=470`（水平居中，无裁切）。
- 现场管理居中独立卡片：390×844 代码卡 `y=252..634`（上下留白均衡），320×568 `y=131..479`，430×932 `y=296..678`；等待态在 320 宽屏采用三列两行信息条，无文字竖排折断；等待/空态/现场管理截图 `output/playwright/v8-320-*.png`、`v8-390-*.png`、`v8-430-*.png`。
- 文案减法后重拍：网页端 `docs/screenshots/web-*.png`（`final-shots.mjs`，演示库干净种子，0 pageerror）、学生端 `docs/screenshots/mini-*.png`（`shots.mjs final stu2`）；额外截图 `mini-profile/apply/attendance/receipt/field-code/field-qr`、`web-field-settings.png`、定位专项 `web-editor-geo/projector-geo/review-geo` 与 `mini-geo-*.png`。

### 0.4 本轮未实测（如实保留）

- 真机微信相机扫码、相册入口不可用、`getLocation` 权限拒绝/隐私弹窗/虚拟定位对抗；本轮未重新连接微信开发者工具（端口 9426 未开启），最终 `mp-weixin` 产物仅验证编译、配置与体积，开发者工具运行核对为 12-23 历史结果。
- 真实弱网/断网与切后台录屏、真实 Redis 进程故障演练、公网 HTTPS 与跨机复现、3 名独立试用者、对照计时、5 分钟录屏。

### 0.5 2026-12-24 下午补测（弱网恢复、键盘与横屏、报表口径）

时间：2026-12-24 11:30–12:50（Asia/Shanghai）；环境同上节（Windows 11、Go 1.27.5、PostgreSQL 17.12、Redis 8.12.2、Node v24.14.1、Playwright 1.66 + Chrome / WebKit 27.2）。本轮改动与补测结果：

1. **弱网/断网回执恢复（`mini/src/pages/attendance.vue`、`mini/src/service.js`）**
   - 提交前断网：不写考勤、不出回执，显示「签到结果待确认 / 联网后自动核对」；恢复网络后轮询回读 `/state`，查明无记录才清理待确认并提示重新输入现场码或重新扫码，不自动重发。
   - 服务端已写入但回执丢失（签到、签退各一次）：待确认仅保存账号、活动、阶段与发起时间（不落盘现场码、二维码、坐标，30 分钟过期）；恢复后回读 `/state` 取得服务端时间戳，回执显示「已同步到「我的劳动」」；同阶段仅一条有效记录，`writes=['in','in','out']`（首次 `in` 在提交前被断网拦截，未达服务端）。
   - 跨标签页换号：另一标签页切换为学生乙后，旧标签页立即离开待确认视图；学生乙看不到学生甲的回执；切回学生甲后恢复「签到成功」回执。
   - 阶段推进后旧签到待确认自动清理并直接进入签退；旧扫描链接不再自动提交，必须由学生确认；`onHide` 期间返回的定位失败/错码/围栏失败在回到页面后仍显示原因。
   - 实测：`qa/recovery.mjs chromium` 与 `qa/recovery.mjs webkit` 均退出 0（各自全新 QA 库）；日志 `output/acceptance/qa-recovery-chromium.log`（blocked 3）、`qa-recovery-webkit.log`（blocked 5）；截图 `docs/screenshots/recovery-20261224/`（含 `chromium-*`、`webkit-*`、`chromium-dialog`、`webkit-dialog`、`webkit-landscape`）。
2. **键盘、横屏与弹层（`mini/src/main.js`、`App.vue`、`AppSheet.vue`、各页面 `role/tabindex`）**
   - H5 自定义元素补齐键盘激活（Enter/Space）、焦点可见样式；弹窗 Tab/Shift+Tab 焦点循环（焦点不在按钮上时 Shift+Tab 从末按钮反向进入）、Esc 关闭、关闭后焦点回到触发控件；弹窗打开时经浏览器/手势返回上一页会自动收起弹层，不残留到上一页执行退出等旧操作；弹层内容高于可视区时初始聚焦按钮滚入可见区；低高度横屏（568×320、字号放大 1.35×）确认/取消并排且完整露出。
   - 实测：`qa/keyboard.mjs` Chromium 与 WebKit 通过（慢网登录/筛选/导航/个人页/退出弹窗焦点循环/横屏放大/取消归位/返回关层）；`qa/hig.mjs recheck` 60 组尺寸 `views 60 issues []`；日志 `qa-keyboard.log`、`qa-hig.log`。
3. **统计口径与报表时间来源（`server/internal/app/reports.go`、`seed.go`）**
   - 活动明细导出的「时间来源」按签到、签退两条原始 `attendance_events.input_method` 组合生成：现场码 / 现场扫码 / 现场码签到、扫码签退 / 扫码签到、现场码签退；JSON 与 CSV 一致；人工核实仍写「人工核实」，无打卡写「无」。种子考勤历史备注改按核验方式标注「6 位现场码（演示数据）」/「现场动态二维码（演示数据）」。
   - 实测：`go test ./internal/app -count=1 -v` → **29/29 通过**（新增 `TestAttendanceSource` 与导出混合来源断言）；`qa/flow.mjs case`（导出 6 行对账）、`qa/batch.mjs`（45 行）、`qa/extra-checks.mjs`、`qa/consistency.mjs` 通过。
   - 人数口径：`qa/leader.mjs` 4 人报名、3 人签到、1 人签退 → 手机「已签退 1/3 人 / 未签退 2 人」、投屏「1/3」「2 人」、服务端逐人一致；`qa/zero-arrivals.mjs` 1 人报名、0 人签到 → 现场名单 1/5、统计 0/0/0、投屏 0/0 与 0 人、导出 1 条 0 分钟（`time_source='无'`）。
4. **LAN 构建与预览**
   - `web`、`mini`（H5 + `mp-weixin`）重新构建；`mp-weixin` 以当时 WLAN 地址为主地址（`VITE_API_ORIGIN=http://192.168.1.238:18080`）并注入备用地址（`VITE_API_ORIGINS=http://192.168.1.70:18080`，运行时另加 `http://127.0.0.1:18080`）；保留 `libVersion: "3.17.4"` 与演示 AppID；`project.private.config.json` 不入包。`go build` 重新生成 `.tools/run/laoji.exe` 与 `server/bin/laoji-api.exe` 并重启演示 API（演示库未重置）。
   - `LJT_UI_HOST=192.168.1.238 node qa/ui-polish.mjs` 与 `127.0.0.1` 均通过（内网 HTTP 无 `crypto.randomUUID` 环境学院审核人/带队人登录、390/320/430 个人页与草稿恢复）。
   - 预览入口（WLAN 为 DHCP，地址在本机 `192.168.1.70` 与 `192.168.1.238` 之间变动过；`.tools/run/hig-lan.mjs` 启动时自动识别当前地址，地址变更后需重启该预览进程；小程序运行时会在候选地址中自动探测）：学生端 `https://<当前WLAN地址>:5443`（本机自签证书）、`http://<当前WLAN地址>:5187`；网页端 `http://<当前WLAN地址>:5186`。
5. **封版包干净解压重建（T44）**
   - 由 `docs/pack_zip.py` 生成 ZIP 后解压到不含 `node_modules`、`dist`、`.tools` 的干净目录：web 与 mini 各自 `npm ci --legacy-peer-deps`（web 166 包）、web 构建（5 个 assets）、mini H5 与 `mp-weixin` 构建、`go vet ./...`（无告警）、`go build ./cmd/api`（33,682,944 字节）与 `go test ./internal/app -count=1` 全部通过（日志 `.tools/logs/fresh-*.log`，测试库 `laoji_test_clean_202612241255`）。ZIP 内不含 `.tools`、`node_modules`、`dist`、证书、私钥、本地密钥脚本与 `project.private.config.json`。

6. **小程序端（`mp-weixin`）加载与底栏修复（微信开发者工具模拟器复核）**
   - 现象：开发者工具模拟器停在启动加载页；控制台报 `GET http://192.168.1.70:18080/api/v1/state net::ERR_EMPTY_RESPONSE`。根因是电脑 WLAN 地址在 DHCP 下从 `.70` 变回 `.238`，而小程序构建时写死了单一地址；同时首页启动加载动画（`Sprout`）在自定义组件宿主节点作为 flex 子项时被压缩成左对齐（用户反馈「这个动画也有问题」）。
   - 修复：`mini/src/service.js` 在 `MP-WEIXIN` 启动时并发探测候选地址的 `/api/v1/health`（已记住地址、构建主地址、`VITE_API_ORIGINS` 备用地址、`http://127.0.0.1:18080`），选用首个可用地址并写入 `ljt-api-origin`；单地址探测超时 1.6 秒、总回退 1.8 秒；请求网络失败后清空探测缓存，下次重新选择。`mini/src/pages/home.vue` 的 `.home.loading` 增加 `justify-content:center`；`Sprout.vue` 的 `.budLoading` 增加 `box-sizing:border-box`。底栏加固：`.dockLens` 增加 `pointer-events:none`；首页点「签到/签退」增加 800ms 防连点与失败提示；在签到/签退页点当前「签到/签退」标签改为刷新当前页状态。
   - 验证：修复后开发者工具模拟器（普通编译，基础库 3.17.4）首页正常加载（学生甲：222 分钟、11 场活动、底栏三项），点底栏「签到/签退」正常进入签到页（地图、6 位输码卡、底栏与「已定位 · 精度 ±65 米」）。加载动画在等价 MP 结构（`view` 全局 `border-box`、`<sprout>` 宿主为 inline 自定义组件）中对比复测：修复前 `loaderStage` 位于 x=24（左对齐），修复后中心 x=195 = 390 宽视口中心，进度条 420ms 内位移（动画运行）。`qa/ui-polish.mjs`（本机与 `192.168.1.238`）复跑通过；截图 `docs/screenshots/wechat-devtools-attendance-20261224.png`。
   - 未验证：真机微信内的底栏触摸、真实定位授权与虚拟定位对抗仍待真机确认；自动化端口 9426 未开启，以上为开发者工具界面操作复核。

**本轮未实测**：真机微信 / 手机 Safari 的真实弱网、切后台、相机扫码、定位权限与虚拟定位对抗；读屏（VoiceOver/TalkBack）、系统大字与真实软键盘；微信开发者工具自动化端口 9426 仍未开启（本轮以开发者工具界面操作复核模拟器，未跑 `qa/wechat.mjs` 自动化）；真实 Redis 进程故障演练；3 名独立试用者与对照计时。

<a id="mp-touch"></a>
### 0.6 2026-12-24 微信模拟器连续点击复测（T46）

Windows 11，微信开发者工具 Stable 2.02.2608080，项目基础库 3.17.4，普通编译。

- 首页能滚动，筛选、学时卡、校区选择器和底栏不响应。18080 端口同时拒绝连接。恢复本机 API 和局域网预览后，首页轮询恢复，点击仍会失效。
- 在内嵌窗口用最小原生页面对照，移除应用框架、业务样式、轮询和下拉刷新后仍能复现。一次首击产生 `touchstart → touchend → tap`，下一次同位置点击计数未增加，连 `touchstart` 也未记录。仅检查一次导航或直接调用绑定函数都会漏掉这类故障。
- 点模拟器下方最右侧的双窗口图标切到独立窗口，原生按钮连续三次计数 1、2、3，每次事件完整。还原临时诊断文件并比对 SHA-256 后，在原业务构建中连续操作。首页全部 10 场切至可报名 9 场，打开社区清扫详情并返回，进入签到/签退，再切到我的劳动，5 条记录筛到 3 条待处理，打开图书馆志愿引导记录。滚动活动列表后打开校园花圃养护详情。普通编译后再次从底栏进入签到页，点「去看看校园活动」返回，切换账号弹窗能打开和取消。
- 独立窗口下远控仍偶发延迟。保持独立窗口，机型切到 Windows 后，用户通过远控确认三个入口可用。内嵌窗口丢失输入的内部原因仍未确定。
- 另一个问题出现在 tap 已送达之后。原先快捷签到新建页面，两次从 tap 到签到页首次 setData 分别为 979 和 1062 毫秒。微信端改为首页内切换签到面板并保留底栏，改造中两次采样从 tap 到首次 setData 为 2 和 1 毫秒，到该轮签到面板最后一次 setData 回调为 117 和 54 毫秒。仅限本机的两组诊断样本，未计入远控传输及屏幕显示。原始时间戳见 `output/mp-touch/before.log` 和 `delay.log`。诊断代码已从构建移除。
- 签到活动详情直达与 H5 浏览器历史继续使用独立页面。手势下拉单独结束刷新，轮询不触发停止下拉操作。未重置演示数据库。

### 0.7 2026-12-24 底栏与页面动效回归（T47）

- 微信独立模拟器 Windows 480×800。在最终构建选择「可报名」，活动从 10 场变成 9 场，进入签到空状态，转至「我的」显示 5 条记录，返回首页仍为 9 场，切到全部恢复 10 场。另验证「待处理」显示 3 条。模拟器没有实际考勤提交。
- `node qa/motion.mjs` 使用本机 H5 预览。390 像素宽的首页和我的双向采样中，单个选中块在 360 毫秒内从左侧移到右侧或反向移动，图标和选中状态即时更新。减少动态效果时首帧已在目标位置。另测签到页前进和返回、320 / 390 / 430 像素宽下连续切换与筛选项对齐。帧图和报告在 `.impeccable/review/motion/`，CSS 时间轴采样无法测出真机帧率。
- `qa/hig.mjs motion` 复查 60 个视图，自动布局检查没有报错。Chromium 和 WebKit 通过慢网、键盘导航、退出确认与取消焦点恢复测试。使用隔离验收库复查现场码、二维码、定位和中断恢复，扫码及定位由浏览器模拟，未验证手机微信和 iOS 原生效果。

<a id="mp-phone"></a>
### 0.8 2026-12-24 手机机型（iPhone 15 Pro Max）触控复核（T48）

- **现象**：用户在独立窗口把机型从 Windows 切到手机后反馈「所有东西都点不动，只能下滑」。查看时模拟器已回到主窗口内嵌状态（没有单独的 `mp-weixin的模拟器` 窗口），首页停在 `pages/home` 的签到/签退空态。
- **复核**：点模拟器下方工具栏最右侧的双窗口图标，重新切出 `mp-weixin的模拟器` 独立窗口（iPhone 15 Pro Max 86%，基础库 3.17.4，普通编译）。在独立窗口内用系统级鼠标点击：底栏「签到/签退」「我的」「首页」依次切换成功；「我的劳动」点「待处理」从 5 条筛到 3 条；点第一条「图书馆志愿引导」进入 `pages/record`（含「申请核对」按钮）；返回后点「首页」回到首页顶部。全部即时响应。
- **结论**：与 §0.6 一致，为微信开发者工具内嵌模拟器的输入问题（当时用最小原生页面同样复现，第二次点击连 `touchstart` 都收不到），页面代码未改动。切换机型后要确认模拟器仍在独立窗口；只要模拟器又嵌回主窗口，就再点一次双窗口图标。真机微信触摸、定位与相机仍未实测。
- **环境与版本**：Windows 11，微信开发者工具 Stable 2.02.2608080，iPhone 15 Pro Max 机型 86%，`mini/dist/build/mp-weixin` 当日构建（未改源码）。

<a id="mp-build"></a>
### 0.9 2026-12-24 首页横排错位和底栏绑定失效（T49）

- 在 iPhone 15 Pro Max 模拟器从活动详情返回，列表只在屏幕右边露出一部分。接口恢复后故障仍在。WXML 调试器显示正文已加载，但根节点仍是 `wrap home loading`，命中横向 flex。控制台还报告将 `1,10,1` 当作 `select` 回调，说明事件收到的值不是方法名。
- 对照两个构建，旧脚本的 `ay` 是已加载标记、`aA` 为组件参数，新模板却将它们分别作为加载中标记和选中回调。现象与脚本和模板版本混用一致。原文件普通编译仍错位，只清编译缓存后再编译便恢复。无法确定具体是哪一次文件更新造成缓存失配。此前只看接口、H5 或页面数据的检查无法识别此类渲染问题。
- 加载容器与正文分开，取消跳转时额外启动的标题转圈，保留下拉刷新及搜索反馈。微信构建改用临时目录，成功后原位同步并核对字节，关闭构建目录热重载，保留本地项目文件。连续构建均校验 81 个产物，第二次更新 0 个。
- 实测独立窗口 iPhone 15 Pro Max。全部 11 场、可报名 9 场，进入详情并返回仍为 9 场，标题无持续转圈。输入「图书」得到 2 场，删空回到 9 场。「我的」6 条筛到待处理 3 条。独立窗口刚打开时有两次远控点按未生效，后续两轮首页、签到、我的、首页全部成功。内嵌窗口远控丢点仍可能发生，未测实体手机。
- `qa/search-feedback.mjs` 所测 H5 慢加载、详情返回后几何位置、搜索和减少动态效果通过。`qa/motion.mjs` 通过。隔离库 `qa/attendance.mjs` 已回读签到、签退并验证空状态文字。新增 `qa/wechat.mjs` 的模拟器底栏绑定与布局断言通过语法检查，9426 端口未开，未跑该自动化脚本。微信端通过开发者工具窗口鼠标操作验收。

## 1. 环境

| 项 | 值 |
|---|---|
| 主机 / 系统 | 本机 Windows 11 Pro for Workstations（win32） |
| Go | go1.27.5 windows/amd64（`.tools/go`） |
| PostgreSQL | 17.12，`127.0.0.1:55432`，演示库 `laoji`，测试库 `laoji_test`，验收库 `laoji_qa_<RunId>` |
| Redis | 8.12.2，`127.0.0.1:56379`（测试用 db1 / 验收用 db12，演示用 db0） |
| Node.js | v24.14.1 |
| 浏览器自动化 | Playwright 1.66.0 + Chrome（headless）；学生端 390×844 触屏，网页端 1440×950 / 1280×768 |
| 微信开发者工具 | Stable 2.01.2510290，本地基础库 3.17.4（`mp-weixin/project.config.json` 固定），游客模式 |
| 时间 | 2026-12-22 晚 — 12-23 04:06 前序；12:58–13:03 定位防作弊初版；17:10–18:30 高德地图选点、松墨暖笺换肤、AppSheet、HIG 自查；**18:45–20:21 最终回归与收尾**（Asia/Shanghai） |

演示服务：`http://127.0.0.1:18080/api/v1`（`server/bin/laoji-api.exe`，Go 测试 25/25 的同一份源码；`deploy/reset-demo.ps1 -Yes` 于 19:04 重置干净种子并重启，加载 `.tools/amap.local.ps1`）。重置后 `/maps/config` 返回 `enabled:true,provider:"amap"`（Key 长度 32，不下发 Web 服务 Key），`A-LIVE1` 场次 18:57–19:57 进行中。

构建产物（最终重建 18:53 HIG 调整后、19:39 合并扫码解析进 `service.js` 后）：
- 网页端 `web/dist`：JS 分片合计约 699 KB（`index` 305.00 + `dates` 368.32 + `codes` 25.39），CSS 约 193 KB（74.45 + 118.95）；含高德地图选点 `GeoMapPicker`、`amap.js`/`amapGeo.js`、松墨暖笺主题与 `mark-pine.svg`。
- 小程序 `mini/dist/build/mp-weixin` 约 1.3 MB（`project.config.json` 已重新固定 `libVersion: "3.17.4"`），H5 `mini/dist/build/h5` 约 1.4 MB；含 `AppSheet`、`sheet.js`、底栏快捷扫码（`.nav-scan`、`parseScanPayload` 位于 `service.js`）。

## 2. 后端测试（2026-12-23 首轮 25/25；最新 28/28 见 §0.1）

```
cd server
go vet ./...
go test ./internal/app -count=1 -v
```

结果：`ok laojitong/internal/app 8.254s`，25 个测试全部 PASS、`go vet ./...` 无告警（18:45 执行；日志：`output/acceptance/go-test.log`）。

| 测试 | 覆盖 |
|---|---|
| `TestEffectiveMinutesClipping` / `TestIntervalOverlapBoundary` / `TestParseAndFormatTime` / `TestTermIDFor` / `TestCSVSafe` | 时间裁剪（120/104/80/102 等）、区间重叠边界、时区/学期推导、CSV 防公式注入 |
| `TestHealthAndAuth` / `TestSeedStateByRole` | 登录、角色隔离、种子初始口径 |
| `TestActivityLifecycleAndValidation` / `TestEnrollmentRulesAndIdempotency` | 发布/驳回/撤销/开场/结场，报名幂等、截止后禁止退出 |
| `TestConcurrentLastSeat` / `TestConcurrentOverlappingEnrollment` / `TestOverlapConflict` | 并发抢最后 1 席只有 1 人成功、并发相交只成功 1 场、交叠定位原场次 |
| `TestAttendanceLiveAndLockout` | 动态码同轮不变、过期/跨场/跨阶段拒绝、错码 5 次锁 60 秒、重放幂等 |
| `TestAutoCloseAndUnstartedClose` | 超窗自动结场幂等、未开展逾期关闭不判缺勤 |
| `TestMissingCheckoutCaseToCreditAndCorrection` | 缺签退 375→480→授分→更正 465→待复核/撤销，原始签退仍为 null |
| `TestBatchDecisionsAndReports` | 组 C 27 正常 3240 分钟 + 3 异常隔离；混批/旧版整批 409；跨门槛与授分；CSV 导出对账 |
| `TestCreditRulesAndConcurrency` | 479/480/481 差额、单学期一次、并发授分/更正不产生过期依据的有效学分 |
| `TestRedisDegradedAndCodeInvalidation` | Redis 不可用返回 503、恢复后新码可用而旧码不复活 |
| `TestGeoMathAndFence` | Haversine/偏移、半径 30/150 米与精度 1–80 米边界、容差 `min(acc/2,20,R/2)`、容差内通过/超出拒绝、非法坐标与 NaN、提示文案、设备标识格式、瞬移阈值、种子定位证据 |
| `TestActivityGeoValidationAndSeed` | 发布必填经纬度/范围校验、草稿可暂缺、发布回读与坐标锁定（FIELD_LOCKED）、学生端隐藏坐标、种子非草稿活动围栏完整、组 C 第 29 人拦截记录（642.5 米）、缺签退记录 `geo_out=null`、state 不暴露原始坐标 |
| `TestGeoFenceAndAntiCheat` | 缺定位/精度 0/0.5/81/120 米/距场地 300 米外/缺设备/非法设备标识均拒绝且零考勤写入并留拦截；错码优先 CODE_INVALID；容差 154 米通过、160 米拒绝；设备摘要落库；同设备多账号 `409 DEVICE_SHARED`；签到/签退双定位；连续 8 次拦截后 429 锁 60 秒 |
| `TestGeoTeleport` | 同一学生 8.3 公里跨校区短时连续签到 → `422 GEO_TELEPORT`、不写事件、记录 `geo_jump` |
| `TestMapConfigOmitsSecrets` / `TestMapSearchProxyAndErrors` / `TestMapRegeoProxy`（新增） | `/maps/config` 仅返回浏览器 Key 且不含 Web 服务 Key；`/maps/search` 向高德 REST 注入 `key/output=JSON`、查询参数正确、数组/空字段归一、坏 POI 过滤、队列上限、422/503/502 错误码映射且响应与日志不含密钥；`/maps/regeo` 返回地址与 GCJ-02 坐标、空结果归一 |

## 3. 双端自动化验收（最终回归：三套全新独立验收库）

启动：`powershell -NoProfile -ExecutionPolicy Bypass -File qa\start.ps1 -Port 1927x`（每次新建独立库 `laoji_qa_<RunId>` 并写入种子；不触碰演示库）。验收脚本通过 `QA_PORT` 指向对应实例；日志均在 `output/acceptance/`。

| 验收库 / 端口 | 脚本与结果 |
|---|---|
| **核心链路库** `laoji_qa_20261223190113`（19278，19:02–19:05） | `flow.mjs case` 退出 0：对账 480 eligible → 480 granted → 465 pending → 465 revoked，历史 10 条，导出对账通过（`qa-flow-case.log`）。`batch.mjs` 退出 0：组 C 27 正常 3240 分钟 + 3 异常不入账；T14/T20 混批与旧版整批拦截；T16/T17/T21（`qa-batch.log`）。`consistency.mjs` 退出 0：T04 50 并发 1 成功其余 409 FULL、T03/T06 重试与相邻/交叠、T23 越权隔离、T21 名册含零记录、T06 撤销回读（`qa-consistency.log`）。`extra-checks.mjs` 退出 0：空表单 7 项字段级校验并聚焦“活动名称”、已认定记录更正入口、verify 保留旧值 120→预览 110/学期 465→455（`qa-extra-checks.log`）。`flow.mjs life` 退出 0：真实等待 126 秒，H5 经浏览器定位注入（场地中心、精度 12 米）完成签到/签退，`联调验收 · 760580` 最终计入 1 分钟（`qa-flow-life.log`）。 |
| **定位防作弊库（最终源码）** `laoji_qa_20261223201934`（19279，20:19–20:21） | `geo-checks.mjs` 退出 0（`qa-geo-checks.log`）：<br>A 围栏发布必填/范围/草稿/发布后锁定/学生端坐标隐藏；<br>B1 缺定位、低精度（0.5/120 米）、距场地 300 米外、缺设备标识拦截且不写考勤；B2 154 米（半径 150+容差 6）通过、160 米拒绝、同设备多账号 `409 DEVICE_SHARED`、记录证据不含坐标；B3 签退围栏/精度拦截与成功证据，总拦截 8 条；B4 跨校区约 8.3 公里瞬移 `422 GEO_TELEPORT`；<br>C1/C2 网页端高德地图加载就绪、搜索“莆田学院紫霄校区”选点（GCJ-02→WGS84 回填）、点击地图选点、校区坐标预设、“使用当前定位”、名单定位列（签/退 N 米）、投屏定位提示、审核抽屉拦截明细；<br>C3 H5 远端定位拦截 → 可操作拦截面板 → 现场签到成功绿色回执（距场地约 25 米、精度 ±12 米）→ 记录页定位证据与拦截列表（`.geoOkDot`）。<br>较早一轮 `laoji_qa_20261223185837`（19277，18:58–18:59）在 HIG 调整后的同一功能版本上同样通过。 |
| **布局与溢出** | `node qa/layout.mjs` 退出 0：1440/1280/390 三个视口无横向溢出、无 pageerror（含新增底栏扫码后的 390 视口；`qa-layout.log`）。 |

**快捷扫码专项（H5 等价页与解析单测，最终构建）**
- `parseScanPayload`（`mini/src/service.js`）：`ljt|A-LIVE1|in|123456`、` ljt|A-01|out|000000 ` 解析正确；缺段、多段、非 `ljt` 前缀、阶段非 `in/out`、非 6 位数字、空活动编号、URL 等 9 组非法输入均返回 `null`。
- 在全新 QA 库 19278 上取 `A-LIVE1` 当前轮次现场码，H5 以 `#/pages/detail?id=A-LIVE1&scan=<现场码>&stage=in` 打开（Playwright 注入场地中心定位、精度 12 米）：详情页在状态刷新后自动调用定位并提交签到，出现 `.geoPass`：“签到定位核验通过 · 距场地 0 米 / 精度 ±12 米 · 围栏 150 米 · 已记录”，无 pageerror（`output/qa/p5-scan-attend.png`）。
- 最终 H5 冒烟（5187）：首页底栏居中「扫码」圆形按钮可见；点击弹出 AppSheet“请在微信小程序内扫码 / 打开「劳纪通」小程序，点底部扫码即可签到或签退。知道了”；活动详情含“定位核验”行；记录页卡片正常；0 pageerror（`output/qa/p5-home-scan.png`、`p5-scan-sheet.png`、`p6-final-home-scan.png`）。
- 微信开发者工具运行期核对（`qa/wechat.mjs`）：**最终构建通过（20:43，退出码 0）**——在开发者工具（游客模式，基础库 3.17.4，自动化端口 9426）内读取编译产物页面数据：学生乙登录 → 首页“还差 105 分钟达标”（375 分钟）→ 详情 A-101（渭庄社区清扫 12 月 25 日 14:00–16:00 可报名、紫霄校区 · 渭庄3-4号学生社区楼下集合）→ 记录 R-285A24C5（待核实、缺签退、签到定位“距场地 14 米 · 精度 ±13 米”、签退定位未采集、申请核对），日志 `output/acceptance/qa-wechat.log`。自动化接口同步截取最终构建在模拟器内的实际渲染：`docs/screenshots/wechat-devtools-home.png`（暖纸底、松墨绿进度、底栏居中松绿圆形「扫码」按钮）、`wechat-devtools-detail.png`（A-101 详情）、`wechat-devtools-record.png`（记录 R-285A24C5）。
- 排障记录：新增底栏快捷扫码时曾拆出独立模块 `mini/src/scan.js`，删除后微信开发者工具增量编译缓存仍引用旧模块，报 `module 'scan.js' is not defined`。已将 `parseScanPayload` 并入既有 `mini/src/service.js`、删除临时模块并重建（当前 `mp-weixin` 产物无任何 `scan.js` 引用），最终构建在工具内正常运行并通过上述核对。
- 微信内底栏「扫码」按钮的可视确认见 `wechat-devtools-home.png`；点击后调用 `uni.scanCode`（仅相机）需在真机/工具弹窗中实际取景，尚未自动化验证其扫码回调，回调后的解析与直达逻辑已由 H5 等价页端到端验证。

## 4. 最终截图（干净演示库 19:04 重置后重拍；定位专项 20:20–20:21 产出）

- 学生端（H5 390×844 @2x，`node qa/shots.mjs final stu2`，0 pageerror）：`mini-login.png`（宋体品牌字标、松绿 logo、Apple 风渐变主按钮）、`mini-home.png` / `mini-home-full.png`（松墨暖笺、底栏居中扫码）、`mini-detail.png` / `mini-detail-full.png`（定位核验行 150 米内·现场定位）、`mini-mine.png`、`mini-record.png` / `mini-record-full.png`（距场地 14 米·精度 ±13 米）。状态走查 `output/shots/state-*.png`（未入交付包）。
- 定位防作弊专项（QA 库 `qa/geo-checks.mjs` 产出并复制）：`web-editor-geo.png`（编辑抽屉高德地图选点、搜索下拉/已定位坐标/围栏 KPI）、`web-projector-geo.png`（投屏定位提示）、`web-review-geo.png`（审核抽屉定位拦截明细）、`mini-geo-ok.png`（H5 签到成功回执）、`mini-geo-blocked.png`（H5 远端拦截面板）、`mini-geo-record.png`（记录页定位证据与拦截列表）。
- 网页端（1440×950 @1.25，`node qa/final-shots.mjs`，0 pageerror）：`web-login.png`、`web-host-dashboard.png`、`web-host-activities.png`、`web-editor.png`、`web-host-roster-list.png`、`web-host-roster.png`、`web-host-projector.png`、`web-host-review.png`、`web-audit-home.png`、`web-audit-stats.png` / `web-audit-stats-full.png` / `web-audit-stats-class.png`、`web-audit-review.png`、`web-audit-preview.png`（暖纸底、松绿主按钮、松墨圆角弹窗/抽屉）。
- 微信开发者工具模拟器：`wechat-devtools-home.png`、`wechat-devtools-detail.png`、`wechat-devtools-record.png`（20:45–20:46 由自动化接口 `miniProgram.screenshot` 截取模拟器画面，585×1130，不含工具外框；最终构建、学生乙；首页可见底栏居中「扫码」圆形按钮）。

## 5. 逐条验收结果（摘要）

合计：**24 条已通过、8 条部分通过、3 条未实测、1 条部分完成**（T31–T36 为定位验证与防作弊用例）。状态口径：**已通过** = 有本机真实接口/双端操作/单测证据；**部分通过** = 已验证其中一部分，其余受条件限制未实测；**未实测** = 本轮未执行；**部分完成** = 交付材料只完成一部分。

| 编号 | 用例 | 状态 | 主要实测值 / 证据 |
|---|---|---|---|
| T01–T06 | 登录隔离、发布必填、重复报名、最后一席、时段边界、取消与撤销 | 已通过 | 见 `ACCEPTANCE.csv`；核心链路库 19:02–19:05 全部通过（flow-case / batch / consistency / extra-checks） |
| T07 | 正常扫码 | 部分通过 | H5 输入同轮 6 位码完成签到/签退，真实等待 126 秒后确认+批量认定=+1 分钟；H5 等价页携带 `ljt|A-LIVE1|in|现场码` 扫码参数直达并自动定位签到成功；微信工具模拟器运行期核对（18:59 构建）；**真机相机扫码未实测** |
| T08 | 相机拒绝 | 部分通过 | 错码 5 次锁 60 秒（go-test）；`onlyFromCamera`、取消不误弹、失败切现场码；H5 底栏扫码给“请在微信小程序内扫码”弹层；**真机相机拒绝/相册入口未实测** |
| T09–T14、T16–T24 | 错场重放、弱网、结场、裁剪、异常区间、批量隔离、漏签退、材料不足、无依据、跨门槛、授分后纠错、审核竞争、统计分母、导出一致、越权、缓存故障 | 已通过（T10/T24 部分通过） | 同前序；核心链路库与 Go 单测日志见 `output/acceptance/` |
| T15 | 漏签退原例 | 已通过 | 375→带队核实 15:45→认定 105→480 eligible；原始签退仍 null（flow-case） |
| T25 | 可达性 | 部分通过 | 1440/1280/390 无溢出；键盘焦点/Esc/字段错误/切号清空；HIG 自查后触控目标 ≥44pt、辅助文字对比度 ≥4.5:1（muted `#58645C`、faint `#626E66`、状态色调整）、减弱动效、按压反馈；**窄屏放大与读屏未实测** |
| T29 | 干净复现 | 部分通过 | 本机空库自动建表+种子、重置、重建均验；**跨机未测** |
| T30 | 交付材料 | 部分完成 | README/DOCX/PRD/PLAN/调研/验收表/截图/ZIP 已备；**5 分钟视频、正式提交与回执未完成** |
| T31 | 定位围栏配置 | 已通过 | 发布必填/范围/草稿默认 150/发布后 FIELD_LOCKED/学生端隐藏坐标（go-test）；网页编辑器高德地图加载、搜索“莆田学院紫霄校区”选点、点击地图选点、预设、使用当前定位、GCJ-02↔WGS84 换算、无 Key 降级（qa-geo-checks C1/C2） |
| T32 | 围栏内定位签到签退 | 部分通过 | API 154 米/±12 米通过并落库、签退 30 米内成功；H5 现场约 25 米签到成功，记录页“距场地 25 米 · 精度 ±12 米”；**真机微信 getLocation 与室内漂移未测** |
| T33 | 围栏外与低精度拦截 | 已通过 | 300 米外 `GEO_OUT_OF_RANGE`、精度 0.5/120/0 `GEO_ACCURACY_LOW`、缺定位 `GEO_REQUIRED`、错码优先 `CODE_INVALID`；不写考勤；拦截明细可查（go-test / qa-geo-checks） |
| T34 | 同设备多账号与瞬移 | 已通过 | 409 `DEVICE_SHARED`；缺/非法设备 422；8.3 公里瞬移 `GEO_TELEPORT`；连续 8 次拦截后 429 锁 60 秒；设备仅存 SHA-256 摘要（go-test / qa-geo-checks） |
| T35 | 定位证据透明与隐私 | 已通过 | 学生记录页定位距离/精度/拦截列表、详情“定位核验”规则弹层、名单定位列与围栏说明、投屏定位提示无姓名、审核抽屉定位行与拦截明细；state 不返回原始坐标/设备摘要；A-B01 `geo_out=null`（qa-geo-checks / 截图） |
| T36 | 权限拒绝与降级提示 | 部分通过 | 定位失败改为可操作拦截面板（重新定位/去设置授权/人工核对说明）与成功回执；区分 PERMISSION/TIMEOUT/INSECURE/UNAVAILABLE/INVALID；服务端缺定位 422 不写事件；H5 远端拦截后现场重试成功；**真机权限拒绝/隐私弹窗/弱网未测** |

## 6. 未验证项与建议补测

1. **真机微信**：相机扫码（`uni.scanCode` + `onlyFromCamera`）、底栏快捷扫码在真实微信中的相机取景与结果回传、拒绝相机后切现场码、相册入口不可用、真机业务域名校验与体验成员访问——需真实 AppID + HTTPS 域名 + 真机；当前 `mp-weixin` 最终构建已在微信开发者工具（游客模式）完成页面数据与模拟器渲染核对，扫码回调后的解析与直达签到由 H5 等价页端到端验证，工具内的 `uni.scanCode` 弹窗/真机相机未自动化覆盖。
1b. **真机定位与虚拟定位对抗**：需在真实 AppID 主体确认类目后申请 `getLocation`、配置 `requiredPrivateInfos` 与《用户隐私保护指引》，在 iOS/Android 真机采集精度分布、授权拒绝/超时/关闭 GPS、室内漂移；用 Android 模拟位置/开发者选项、iOS 模拟定位与 Chrome DevTools Sensors 做对抗采样，确认只能标记与人工复核而不能宣称“杜绝虚拟定位”。当前仅验证 H5 Playwright 注入定位、API 规则、高德地图选点与开发者工具页面数据。
2. **高德配额、断网与真机 WebView**：当前本机调用真实高德 Web 服务 REST 成功（搜索/逆地理编码），JS SDK 通过动态脚本加载。未做配额打满/限流、断网时的降级体验（代码有失败态与重试/降级按钮）、企业证书与生产配额申请。高德 Key 只在本机 `.tools/amap.local.ps1`，不随包交付；换机部署需自备 Key 或接受无地图的降级模式。
3. **公网联调**：按 `deploy/ENVIRONMENT.md` 部署后，在独立电脑与真机做 10 次跨端更新计时（目标 5 秒内一致）。
4. **弱网与断网**：切后台/丢响应/断网恢复的录屏（可用 Chrome DevTools offline 或手机飞行模式补测）。
5. **独立试用与审核效率**：找 3 位未参与同学完成“找活动报名→解释少算→找到核对入口”并计时；一位扮演审核人做 30 人 3 异常对照。
6. **真实 Redis 故障演练**：停掉 Redis 进程，确认页面提示与恢复行为（接口测试已覆盖逻辑）。
7. **跨机干净复现**：在另一台电脑按 README 从零复现（含 `npm ci`、Go 模块下载、`deploy/windows/start-all.ps1`、自备或省略 `.tools/amap.local.ps1`）。
8. **录屏与提交**：按 `docs/DEMO_SCRIPT.md` 在干净演示库录制 ≤5 分钟视频；回填报名表链接、确认仓库权限与收件回执。

### 本轮视觉自查（Apple HIG 视角，实际量测与修正）

| 检查项 | 发现 | 处理 / 结果 |
|---|---|---|
| 对比度（小字 4.5:1、大控件 3:1） | `muted #6A756D` 在暖纸底仅 4.25:1；`faint #98A29A` 仅 2.3–2.6:1；部分状态/提示文字 3.3–4.0:1；网页端多处冷浅灰文字 <4.5:1 | 令牌改为 `muted #58645C`、`faint #626E66`、`green #256C4C`，内联浅灰改为 `#5F6B63/#626E66/#6F7B73`，网页端 `.amber/.green/.orange/.dates .dim/.pvRow em/.geoPickedIc/.geoBadge*` 等统一到暖色 AA 组合；复扫无残留冷蓝浅色文字（白字/浅字仅用于深底） |
| 触控目标 ≥44pt | `.textBtn` 40、`.switchBtn` 34、筛选胶囊 `.chip` 36、`.selectPill` 34、`.resetBtn` 35、`.geoPair` 42 | `.textBtn` 直接 44；其余用 `::before` 扩展命中区至 44（`elementFromPoint` 在按钮上/下缘 4–5px 命中确认）；`.geoHint` 胶囊化 22px |
| 字号下限 | 首页/记录页多处 10.5px 说明文字 | 统一提升到 11–11.5px；页面标题 / 详情锚点 23–34px、正文 15px、按钮 16.5px，层级对齐 iOS 常用字号梯度 |
| 按压/状态反馈 | 首页卡片、筛选胶囊、底栏缺少按压反馈 | 新增 `.card:active` 轻微缩放、`.chip/.selectPill/.switchBtn:active` 透明度、`.nav-item:active`、`.scanOrb` 缩放；`prefers-reduced-motion` 下禁用位移 |
| 弹层 | `uni.showModal` 各端样式简陋 | 统一 `AppSheet` 底部工作单：28px 顶圆角、抓手下拉条、图标、标题/描述、编号要点、堆叠主按钮（危险操作红色渐变）+ 取消；遮罩点击关闭；安全区 padding；减弱动效适配 |
| 颜色语义与克制 | 旧版大面积蓝色按钮/文字/冷灰底 | 换为「松墨 · 暖笺」：单一深松绿主色 + 暖纸中性色 + 琥珀/红仅作语义；冷蓝浅色令牌全部清除（余 `#D3E2D9` 仅用于深底选中项） |
| 通知与环境 | H5 顶栏/底栏冷白、底栏为实色 | H5 `pages.json` 导航底色 `#F4F1EA`；底栏改暖纸半透明 + `backdrop-filter blur(18px)` + 细顶线；居中扫码圆形按钮 52px |
