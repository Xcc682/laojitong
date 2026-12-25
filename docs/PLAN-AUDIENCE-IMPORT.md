# PLAN：活动发布对象与参加名单直接导入实施计划

## 阶段 1：数据库与后端（`server/internal/app/`）

1. **`db.go`**：
   - `activities` 新增 `audience_scope text NOT NULL DEFAULT 'all'` 与 `audience_targets jsonb NOT NULL DEFAULT '[]'::jsonb`。
   - 为 `audience_scope` 添加 `CHECK (audience_scope IN ('all','college','major','class'))`（兼容幂等升级）。
2. **`models.go`**：
   - `ActivityRow` 增加 `AudienceScope string`、`AudienceTargets []AudienceTarget`。
   - `activityCols` / `scanActivity` / `buildActivityJSON` 读写并输出 `audience_scope`、`audience_targets`、`audience_summary`。
3. **`audience.go`**（新文件）：
   - 定义 `AudienceTarget`、`parseAudienceInput()`、`validateAudience()`、`formatAudienceSummary()`。
   - 实现 `studentMatchesAudience(u, className, majorKey, act)` 与 `loadStudentAudienceInfo()`。
   - 实现 `GET /api/v1/audience/options`：返回全校 `colleges -> majors -> classes` 树形统计（含学生人数）。
   - 实现 `importParticipantsTx()` 与 `POST /api/v1/activities/:id/import-participants`（支持按 `student_no` 或 `account` 匹配、自动升格 `pending`、创建 `records(status='active')`、检查带队与时间冲突、检查容量、返回完整报告）。
4. **接入现有路由与校验**：
   - `activities.go`：`activityInput` 增加 `audience_scope`、`audience_targets`、`pre_enroll_accounts`；`createActivity` 与 `patchActivity` 在同事务内保存发布对象并执行初始导入。
   - `activities.go`（`enrollment`）：非定向且无历史报名/带队关系的学生拒绝返回 `403 OUT_OF_AUDIENCE`。
   - `state.go`：学生端仅返回匹配发布对象或本人已有 `enrollments`/带队关系的活动。
   - `fences.go`：未匹配且未报名/未带队的学生返回 `404`。
   - `http.go`：注册 `GET /audience/options` 与 `POST /activities/:id/import-participants`。
5. **测试（`audience_import_test.go`）**：
   - 覆盖 `all/college/major/class` 四类可见性与 `403 OUT_OF_AUDIENCE` 强校验。
   - 覆盖创建时导入直通 `active` + 建 `records` + 剩余名额竞争。
   - 覆盖发布后补录超额拦截（`422`）、重复幂等、`pending` 升格、带队人跳过、未知账号报告、时间冲突跳过。
   - 全量跑通相关旧测试 + 新测试。

## 阶段 2：Web 管理端（`web/src/`）

1. **`web/src/components/AudiencePicker.vue`**（新组件）：
   - 4 档清爽分段切换：**`全校` | `按学院` | `按专业` | `按班级`**。
   - 自动拉取 `GET /api/v1/audience/options`，选项带实时人数统计（如 `24会计1班 · 6人`），支持搜索多选。
2. **`web/src/components/ParticipantImporter.vue`**（新组件）：
   - 支持 **粘贴学号/账号**（Excel 列直粘，自动按换行/逗号/空格/制表符切分去重）、**上传 `.csv`/`.txt`**、**名册搜索勾选**。
   - 实时展示已选名单标签、人数与容量剩余提示（导入人数超总名额时提供一键「调整名额」按钮）。
   - 发布后调用导入接口时展示结构化结果报告（新增 / 已在名单 / 升格 / 冲突 / 未找到）。
3. **接入 `Editor.vue` 与 `Roster.vue`**：
   - `Editor.vue` 新增 **「发布对象」** 与 **「直接导入名单」** 分区，提交时携带 `audience_scope`、`audience_targets`、`pre_enroll_accounts`。
   - `Roster.vue` 顶部增加「导入名单」按钮，可对已发布活动补录导入，并在头部展示发布对象摘要。
   - `Activities.vue` 列表卡片展示非全校活动的简洁范围标签。

## 阶段 3：小程序学生端（`mini/src/`）

1. `mini/src/pages/home.vue` & `detail.vue`：当活动 `audience_scope !== 'all'` 且有 `audience_summary` 时，在信息区轻量展示范围徽章（如 `仅限 24会计1班`），零冗余文案。
2. 被导入学生因服务端已返回 `enrollment_state='active'` + `records`，无需改打卡逻辑即可直接看到 **`已报名`** 并参与签到/签退。

## 阶段 4：验证、构建与上线

1. 在隔离库运行 Go 单元测试 + 集成测试，交叉编译 Linux 二进制 `laojitong-linux-amd64`。
2. 构建 `web` 管理端、生产 `mini` H5（`/h5/`）与 `mp-weixin`（`https://lj.xcxhy.xyz`）。
3. Playwright 核验 Web 管理端「发布对象 / 导入名单」界面与学生端展示效果。
4. 同步部署到 `121.41.231.233`（备份旧包，不碰 `api/.env` 与 `uploads/`），核验 `/api/v1/audience/options` 与健康状态。
5. 提交至 `main`。
