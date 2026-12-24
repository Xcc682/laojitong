# 演示图片、图标与外部素材来源

> 本清单只登记**作品内实际随包分发的演示素材**。所有活动封面的原图均来自 Wikimedia Commons，仅用于竞赛演示的界面占位，**并非莆田学院或任何真实活动的现场照片**，不代表真实活动地点、参与者或主办方。正式上线前请替换为经授权的实景图或自摄图片。

## 1. 活动封面（`web/public/covers/*.jpg` 与 `mini/src/static/covers/*.jpg`）

处理方式：按 3:2 居中裁剪（竖图取中段），缩放至 1080×720（网页）或 760×507（小程序），JPEG 压缩。未改变画面内容。按 CC BY-SA 要求署名原作者与许可，裁剪后的版本沿用相同许可。

| 作品内文件 | 对应的演示活动（按标题关键词匹配） | 原图 | 作者 | 许可 | 来源页 |
|---|---|---|---|---|---|
| `cleanup.jpg` | 渭庄社区清扫 / 校园清扫 / 环境清洁 | [04_22_2022 Sure We Can volunteer clean-up crew April Earth Day Brooklyn, NYC](https://commons.wikimedia.org/wiki/File:04_22_2022_Sure_We_Can_volunteer_clean-up_crew_April_Earth_Day_Brooklyn,_NYC.jpg) | Wil540 art | CC BY-SA 4.0 | https://commons.wikimedia.org/wiki/File:04_22_2022_Sure_We_Can_volunteer_clean-up_crew_April_Earth_Day_Brooklyn,_NYC.jpg |
| `garden.jpg` | 校园花圃养护 / 校园绿化养护 | [Tarleton State University Sustainable Teaching Garden](https://commons.wikimedia.org/wiki/File:Tarleton_State_University_August_2017_10_(Sustainable_Teaching_Garden).jpg) | Michael Barera | CC BY-SA 4.0 | https://commons.wikimedia.org/wiki/File:Tarleton_State_University_August_2017_10_(Sustainable_Teaching_Garden).jpg |
| `library-shelf.jpg` | 图书馆书架整理 / 社区书屋整理 | [San Diego City College Learning Resource bookshelf](https://commons.wikimedia.org/wiki/File:SanDiegoCityCollegeLearningResource_-_bookshelf.jpg) | Joe Crawford（Moorpark, California） | CC BY 2.0 | https://commons.wikimedia.org/wiki/File:SanDiegoCityCollegeLearningResource_-_bookshelf.jpg |
| `library-hall.jpg` | 图书馆志愿引导 | [Long Room Interior, Trinity College Dublin](https://commons.wikimedia.org/wiki/File:Long_Room_Interior,_Trinity_College_Dublin,_Ireland_-_Diliff.jpg) | Diliff | CC BY-SA 4.0 | https://commons.wikimedia.org/wiki/File:Long_Room_Interior,_Trinity_College_Dublin,_Ireland_-_Diliff.jpg |
| `cafeteria.jpg` | 食堂志愿服务 / 食堂秩序维护 | [Infosys Electronic City Cafeteria](https://commons.wikimedia.org/wiki/File:Infosys.Electronic.City.Cafeteria.JPG) | Zondor（English Wikipedia） | CC BY-SA 3.0 | https://commons.wikimedia.org/wiki/File:Infosys.Electronic.City.Cafeteria.JPG |
| `bikes.jpg` | 自行车整理 | [Bicycle parking at Alewife station, August 2001](https://commons.wikimedia.org/wiki/File:Bicycle_parking_at_Alewife_station,_August_2001.jpg) | Arnold Reinhold | CC BY-SA 3.0 | https://commons.wikimedia.org/wiki/File:Bicycle_parking_at_Alewife_station,_August_2001.jpg |
| `track.jpg` | 操场清洁 | [Athletics track](https://commons.wikimedia.org/wiki/File:Athletics_track.jpg) | Elaron | CC BY 2.0 | https://commons.wikimedia.org/wiki/File:Athletics_track.jpg |
| `archive.jpg` | 档案室整理 | [Fondos archivo](https://commons.wikimedia.org/wiki/File:Fondos_archivo.jpg) | Archivo-FSP | CC BY-SA 3.0 | https://commons.wikimedia.org/wiki/File:Fondos_archivo.jpg |
| `hallway.jpg` | 教学楼走廊清洁 | [Luhrs Tower Hallway](https://commons.wikimedia.org/wiki/File:Luhrs_Tower_Hallway.jpg) | Visitor7 | CC BY-SA 3.0 | https://commons.wikimedia.org/wiki/File:Luhrs_Tower_Hallway.jpg |
| `volunteers.jpg` | 校园文明引导 / 校园秩序维护 / 默认封面 | [Vilnius Marathon 2015 volunteers](https://commons.wikimedia.org/wiki/File:Vilnius_Marathon_2015_volunteers_by_Augustas_Didzgalvis.jpg) | Augustas Didžgalvis | CC BY-SA 4.0 | https://commons.wikimedia.org/wiki/File:Vilnius_Marathon_2015_volunteers_by_Augustas_Didzgalvis.jpg |

许可原文：
- CC BY 2.0 — https://creativecommons.org/licenses/by/2.0/
- CC BY-SA 3.0 — https://creativecommons.org/licenses/by-sa/3.0/
- CC BY-SA 4.0 — https://creativecommons.org/licenses/by-sa/4.0/

匹配逻辑（仅依据活动标题，不改服务端数据）：
- 网页：`web/src/store.js` 的 `coverOf()`
- 小程序：`mini/src/service.js` 的 `cover()`

未选用的候选图（`community-garden`、`beach-cleanup`、`litter`）仅留存在本机 `output/covers-src/`，不随作品分发。

## 2. 项目自绘/生成素材

| 文件 | 说明 |
|---|---|
| 高德地图底图 / POI / 逆地理编码（运行时） | 网页端新建/编辑活动的地图选点由高德开放平台 Web 端 JS API 2.0 与 Web 服务 REST 提供，底图与 POI 数据版权归高德所有（GCJ-02）。Key 来自团队自有的「学得通透」项目本地配置，写入本机 `.tools/amap.local.ps1`，不在源码/文档/交付包内；评委环境无 Key 时自动降级为校区坐标预设与手动经纬度，不影响其他功能。 |
| 配色与字体参考 | 不复制任何第三方品牌资产或字体文件：配色参考 Airbnb（单一强调色克制使用）、Linear（近无彩色 + 单一 accent）的公开设计分析；字体使用系统字体栈（`-apple-system` / `SF Pro Text` / `PingFang SC` / `Microsoft YaHei`）与系统宋体（`Songti SC` / `STSong` / `Noto Serif SC` 回退），无网络字体下载。 |
| `web/public/campus.jpg`、`mini/src/static/campus.jpg` | 本项目为界面装饰使用 AI 图像工具生成的校园公益劳动插画（浇水、护苗场景），不是任何学校的实景照片；小程序内压缩为 1200×400。 |
| `web/public/mark.svg`、`web/public/mark-pine.svg`、`web/public/mark.png`、`mini/src/static/mark.png` | 项目自绘标志（松墨绿渐变底、暖白叶与金色圆点），由 `mark.svg` 经 Playwright 透明背景导出 320×320 PNG；`mark-pine.svg` 为换肤后侧栏引用副本。 |

## 3. 第三方前端依赖与许可

许可证原文见 `docs/licenses/`：

| 依赖 | 版本 | 许可 | 用途 |
|---|---|---|---|
| Vue | 3.5.x（web）/ 3.4.21（uni-app 锁定） | MIT | 双端视图层 |
| Element Plus | 2.14.10 | MIT | 网页组件库（按需引入） |
| lucide-vue-next | 0.468.0 | ISC | 网页图标 |
| qrcode | 1.5.4 | MIT | 现场二维码生成 |
| dayjs | 1.11.x | MIT | 时间格式化 |
| uni-app / uni-app-plus 等 | 3.0.0-5030920261208001 | Apache-2.0 | 小程序跨端框架 |
| uni-ui | 1.5.12（安装包实际版本） | Apache-2.0（以安装包内 LICENSE 为准；与仓库页标注不同） | 小程序图标组件 |
| Gin | 1.12.0 | MIT | Go HTTP 框架 |
| pgx/v5 | 5.13.0 | MIT | PostgreSQL 驱动 |
| go-redis/v9 | 9.24.1 | BSD-2-Clause | Redis 客户端 |
| golang.org/x/crypto | 0.62.0 | BSD-3-Clause | 密码散列 |

## 4. 公开资料引用（只作调研依据，不随程序分发）

调研报告 `research/`、`RESEARCH.md` 中引用的高校规则、竞品与开源项目仅作为分析与设计依据；开源项目均未复制代码进入本仓库。详见 `RESEARCH.md`。


## 5. 演示场地坐标（定位围栏用）

- 两校区中心近似坐标参考 OpenStreetMap 公开地理数据（© OpenStreetMap contributors，Open Database License 1.0，https://www.openstreetmap.org/copyright）：紫霄校区约 (25.5118, 119.0483)、学园校区约 (25.4487, 119.0039)。
- 各活动场地为在上述中心附近人工偏移的**演示坐标**（WGS84），用于签到/签退地理围栏演示，并非校园测绘坐标，不得用于真实导航或定位。
- 微信小程序定位接口文档与竞品防作弊资料引用见 `research/geo-anticheat.md`。
