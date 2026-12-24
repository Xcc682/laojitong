# 劳纪通 · 本机开发环境说明（Windows）

> 记录时间：2026-12-22 22:35（Asia/Shanghai）。所有版本均为本机实测值，不使用"最新版"等浮动描述。
> 脚本用法速查见 [windows/README.md](windows/README.md)。

## 1. 结论一览

| 组件 | 实测版本 | 安装位置（均为便携解压） | 入口 |
|---|---|---|---|
| Go | `go1.27.5 windows/amd64` | `F:\ai软件\.tools\go` | `.tools\go\bin\go.exe` |
| PostgreSQL | `17.12`（x86_64-windows，MSVC 19.51 构建） | `F:\ai软件\.tools\pgsql`（含 `bin/lib/share/include`，含 `psql`、`pg_dump`、`pg_restore`、`createdb` 等完整客户端） | 经盘符 `P:\pgsql\bin\` |
| Redis | `8.12.2`（第三方 Windows msys2 构建） | `F:\ai软件\.tools\redis` | `.tools\redis\redis-server.exe`、`redis-cli.exe` |

| 连接 | 值 | 状态 |
|---|---|---|
| PostgreSQL | `postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable` | 已启动并验证，仅监听 `127.0.0.1:55432` |
| Redis | `127.0.0.1:56379`，无密码（`redis://127.0.0.1:56379/0`） | 已启动并验证，仅监听 `127.0.0.1:56379` |

未使用 Docker（Docker 守护进程未运行）、未启动或修改 WSL（Ubuntu-24.04 保持 Stopped）、未注册 Windows 服务/计划任务、未改任何全局或用户环境变量、未改其他项目服务。

## 2. 目录结构

```
F:\ai软件\
├─ .tools\                     # 本地依赖、数据与缓存（含 .gitignore = *，不提交）
│  ├─ go\                      # Go 1.27.5 工具链
│  ├─ pgsql\                   # PostgreSQL 17.12 便携二进制（完整发行内容）
│  ├─ redis\                   # Redis 8.12.2 Windows 构建 + redis.local.conf（本项目启动用配置）
│  ├─ data\pg\                 # PostgreSQL 数据目录（initdb 生成，PG_VERSION=17）
│  ├─ data\redis\              # Redis 数据：dump.rdb + appendonlydir\
│  ├─ logs\                    # postgres.log、redis.log、redis.stderr.log、pg-initdb.*.log
│  ├─ run\                     # redis.pid 等运行期文件
│  ├─ gopath\                  # GOPATH：pkg\mod 模块缓存、bin
│  ├─ gocache\                 # GOCACHE 构建缓存
│  └─ .gitignore               # 内容为 "*"
└─ deploy\
   ├─ ENVIRONMENT.md           # 本文件
   └─ windows\
      ├─ README.md             # 命令速查与注意事项
      ├─ common.ps1            # 共享常量/端口探测/ASCII 盘符映射
      ├─ env.ps1               # 当前会话的 PATH 与连接环境变量
      ├─ start-all.ps1         # 幂等启动（首次自动 initdb + 建库）
      ├─ stop-all.ps1          # 优雅停止
      ├─ status.ps1            # 只读状态
      └─ verify.ps1            # 功能验证（无残留）
```

## 3. 启动、停止与验证

在 `F:\ai软件` 下用 Windows PowerShell 执行（无需管理员）：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\start-all.ps1   # 启动（幂等）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\status.ps1      # 状态
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\verify.ps1      # 功能验证，退出码 0=全部通过
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\stop-all.ps1    # 优雅停止，数据保留
```

需要在本会话里直接用 `go` / `psql` / `redis-cli` 时先加载环境（只影响当前进程）：

```powershell
. .\deploy\windows\env.ps1
go version          # go version go1.27.5 windows/amd64
psql -c "select 1"  # 已带 PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE
redis-cli ping      # PONG
```

`env.ps1` 设置的变量：

- Go：`GOROOT=.tools\go`、`GOPATH=.tools\gopath`、`GOMODCACHE=.tools\gopath\pkg\mod`、`GOCACHE=.tools\gocache`、`GOBIN=.tools\gopath\bin`、`GOTOOLCHAIN=local`（不隐式下载工具链）、`GOPROXY=https://goproxy.cn,https://mirrors.aliyun.com/goproxy/,direct`、`GOSUMDB=sum.golang.org`；把 `.tools\go\bin`、`.tools\pgsql\bin`、`.tools\redis` **追加**到进程 `PATH` 末尾（追加而非前置，避免 `.tools\pgsql\bin\python.exe` 覆盖系统 Python）。
- 数据库：`DATABASE_URL=postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable`、`PGHOST=127.0.0.1`、`PGPORT=55432`、`PGUSER=laoji`、`PGPASSWORD=laoji_local`、`PGDATABASE=laoji`、`PGSSLMODE=disable`。
- Redis：`REDIS_ADDR=127.0.0.1:56379`、`REDIS_URL=redis://127.0.0.1:56379/0`、清空 `REDISCLI_AUTH`。
- 地图（可选）：`env.ps1` 末尾以纯 ASCII 代码加载 `.toolsamap.local.ps1`（若存在），设置 `LJT_AMAP_JS_KEY`（浏览器底图）、`LJT_AMAP_WEB_KEY`（仅服务端搜索/逆地理编码）与 `LJT_AMAP_SECURITY_CODE`（高德 JS API 2.0 安全密钥，仅服务端 `/_AMapService` 代理注入）。三个变量缺一时 `/maps/config` 返回 `enabled:false`，地图自动降级为校区预设/手动经纬度。该文件是本机私有配置，**不提交、不进入文档与交付 ZIP**（键值也不会写入日志或文档）。

`start-all.ps1` 的行为：先探测端口，已在监听则不动；否则 `pg_ctl start`（隐藏窗口）/ `Start-Process -WindowStyle Hidden` 启动 Redis；PostgreSQL 就绪后检查并补建 `laoji` 库；最后打印连接串。失败时退出码 1 并给出日志路径。

`stop-all.ps1`：Redis 用 `redis-cli shutdown save`（AOF+RDB 落盘），PostgreSQL 用 `pg_ctl stop -m fast`；Redis 兜底强制停止前会核对进程路径必须是 `.tools\redis\redis-server.exe`。

## 4. PostgreSQL 配置（实际生效值）

- 初始化参数：`initdb -U laoji -E UTF8 --locale=C --auth-local=trust --auth-host=scram-sha-256 --pwfile=...`（`laoji` 为超级用户，密码 `laoji_local`）。
- `.tools\data\pg\pg_hba.conf`（initdb 默认生成，未改）：仅 `local ... trust` 与 `host all all 127.0.0.1/32 scram-sha-256`、`host all all ::1/128 scram-sha-256`（Windows 无 Unix 域套接字，实际 TCP 登录走 scram-sha-256，错误密码会被拒绝，见验证 5.2）。
- `.tools\data\pg\postgresql.conf` 末尾追加：

```ini
listen_addresses = '127.0.0.1'
port = 55432
max_connections = 100
password_encryption = scram-sha-256
logging_collector = off
log_destination = 'stderr'
log_min_messages = warning
timezone = 'Asia/Shanghai'
```

- 服务器日志：`.tools\logs\postgres.log`（由 `pg_ctl -l P:\logs\postgres.log` 重定向）。
- 现有数据库：`laoji`（约定业务库，UTF8 / libc / C）、`laoji_qa`（联调期间由其他成员创建，本工作未改动）、`postgres`、`template0/1`。
- 说明：首次 `initdb` 由 `start-all.ps1` 完成；等脚本可用于启动时 `laoji` 库已由并行成员先行创建，脚本检测到后直接复用。`createdb` 路径另行用临时库 `ljt_persist_probe` 验证通过（随后已 `dropdb` 删除）。

## 5. Redis 配置（实际生效值）

配置文件 `.tools\redis\redis.local.conf`（启动命令：`redis-server.exe redis.local.conf`，工作目录 `.tools\redis`）：

```
bind 127.0.0.1
port 56379
protected-mode yes
dir F:/ai软件/.tools/data/redis
dbfilename dump.rdb
save 300 10
save 60 10000
appendonly yes
appendfilename "appendonly.aof"
appendfsync everysec
logfile F:/ai软件/.tools/logs/redis.log
loglevel notice
```

- 无密码，仅回环；启动日志会提示 `Redis does not require authentication`，这是约定的本地开发配置。
- 持久化：AOF（`appendonlydir\`）+ RDB（`dump.rdb`），已验证 stop → start 后键值保留。
- 随包附带的 `redis.conf`、`sentinel.conf`、`start.bat` 是发行包原样文件，本项目不使用（`start.bat` 会用默认 6379 端口）。

## 6. 下载来源、校验值与许可登记

本机直连情况：`go.dev` 超时、`get.enterprisedb.com` 约 20–40 KB/s、GitHub Release CDN 单连接约 25–150 KB/s、`maven.aliyun.com` / `mirrors.aliyun.com` 约 0.6–8 MB/s。

| 组件 | 文件 | 大小（字节） | SHA-256 | 来源与校验方式 | 许可 |
|---|---|---|---|---|---|
| Go 1.27.5 | `go1.27.5.windows-amd64.zip` | 79,174,232 | `d32fac0b088b92c35df5c230fd5e8a71f3b68c5196c5c53dd349cbcb989e1847` | 版本与校验值取自官方 `https://go.dev/dl/?mode=json`（当时 stable 为 go1.27.5、go1.26.12）；因官方源超时，从阿里云镜像 `https://mirrors.aliyun.com/golang/go1.27.5.windows-amd64.zip` 下载，SHA-256 与官方一致后解压 | BSD-3-Clause（`.tools\go\LICENSE`） |
| PostgreSQL 17.12 | `postgresql-17.12.0-x86_64-pc-windows-msvc.tar.gz` | 49,402,184 | `11c843939c303aceb70ad79d4c3c27da4b7dec2ffb2d5022ec8edd501517b21b` | GitHub `theseus-rs/postgresql-binaries` Release `17.12.0`（校验值取自 Release 页面资产摘要）；包内 `source-input.json` 显示源码来自官方 `REL_17_12`（commit `702b3dc86d35bcc08c8e23cffa3c4d9fe9d32c85`）、无源码补丁；`build-manifest.json` 显示 MSVC 工具链、启用 ICU/OpenSSL/LZ4/ZSTD/XML/XSLT/Python | PostgreSQL License（`.tools\pgsql\LICENSE`、`COPYRIGHT`） |
| Redis 8.12.2 | `Redis-8.12.2-Windows-x64-msys2.zip` | 16,070,695 | 该仓库未发布校验和（未校验） | GitHub `redis-windows/redis-windows` Release `8.12.2`；仓库自述为按官方 Redis 源码为 Windows 编译的第三方构建（MSYS2 运行时，附 `msys-*.dll`），声明与 Redis Ltd. 无关、仅建议本地开发使用 | Redis 8.x 为 AGPLv3 / RSALv2 / SSPLv1 三许可（使用方可择一）；Windows 打包仓库自身的许可不改变 Redis 本身许可 |

未采用的备选：EDB 官方 `postgresql-17.7-1-windows-x64-binaries.zip`（速度过慢，放弃）；Zonky `embedded-postgres-binaries-windows-amd64:17.7.0`（Maven Central/阿里云镜像，SHA-1 一致，但仅含 `initdb/pg_ctl/postgres` 三个可执行文件，缺 `psql/pg_dump`，未采用）；Docker（守护进程未运行）；WSL（未启动）。

> 说明：theseus-rs 的 PostgreSQL 包与 redis-windows 的 Redis 包均为第三方构建/打包（非 EDB 签名安装包、非 Redis 官方 Windows 发行版）。仅用于本机开发联调；正式部署请使用官方发行版（Linux 容器或官方安装包）。

## 7. 关键设计：为什么用 `subst P:`

- 现象：在本项目路径（`F:\ai软件\...`，含中文）下直接运行 `.tools\pgsql\bin\initdb.exe`，在 `performing post-bootstrap initialization` 阶段失败：`FATAL: invalid byte sequence for encoding "UTF8": 0xc8 0xed`（`0xc8 0xed` 是 "软" 的 GBK 编码）。把同一套二进制复制到纯 ASCII 路径后 `initdb` 成功，确认是 PostgreSQL on Windows 的程序路径不能含非 ASCII 字符（Zonky 17.7 与 theseus 17.12 两个构建表现一致）。
- 本卷 F: 未启用 8.3 短文件名（`GetShortPathNameW("F:\ai软件")` 原样返回），无法用短路径规避。
- 方案：`subst P: "F:\ai软件\.tools"`，之后 PostgreSQL 一律通过 `P:\pgsql\bin\...`、`P:\data\pg`、`P:\logs\postgres.log` 访问。`subst` 是当前登录会话内的 DOS 设备映射：不写文件、不改注册表、不需要管理员权限，注销/重启后自动消失；`common.ps1` 的 `Get-ToolsDrive` 会复用已存在的映射（通过 `X:\pgsql\bin\postgres.exe` + `X:\redis\redis-server.exe` 探测），否则在 `P:`–`Z:` 中取第一个空闲盘符重新映射。`start-all.ps1`、`stop-all.ps1`、`status.ps1`、`verify.ps1` 都会自动调用。
- 已验证：执行 `subst P: /D` 后运行 `status.ps1`，`P:` 被自动重建且查询正常。
- 其他组件（Go、Redis、psql 客户端）在中文路径下工作正常：Go `go run` 已实测；Redis 以真实路径运行并读写实测；`psql` 通过 `P:` 调用。

## 8. 验证证据（2026-12-22 22:28–22:35 实测）

### 8.1 `status.ps1`（22:35:08）

```
=== Tool versions ===
go      : go version go1.27.5 windows/amd64
postgres: postgres (PostgreSQL) 17.12
redis   : Redis server v=8.12.2 sha=00000000 0 malloc=libc bits=64 build=f4ff5f4edef7af86
pg drive: P: -> F:\ai软件\.tools

=== Listening sockets (loopback only expected) ===
postgres: 127.0.0.1:55432 LISTENING pid=50872 (postgres)
redis   : 127.0.0.1:56379 LISTENING pid=49612 (redis-server)

=== Service probes ===
pg ok: laoji / laoji / 127.0.0.1:55432 / PostgreSQL 17.12 on x86_64-windows
redis: PING -> PONG
```

### 8.2 `verify.ps1`（22:35:08，退出码 0）

```
=== PostgreSQL  (127.0.0.1:55432, db=laoji, user=laoji) ===
[PASS] TCP login with wrong password rejected (scram-sha-256 enforced)
[PASS] connect + identity: laoji | laoji | 127.0.0.1:55432 | PostgreSQL 17.12 on x86_64-windows
[PASS] server reports loopback 127.0.0.1:55432
[PASS] transactional write/read round-trip, UTF-8 bytes verified: BEGIN CREATE TABLE INSERT 0 1 rows=1 chars=8 utf8hex=68656c6c6f2de58ab3e58aa8 ROLLBACK
[PASS] no probe table left behind

=== Redis  (127.0.0.1:56379, no password) ===
[PASS] PING -> PONG (no auth required)
[PASS] INFO server: redis_version:8.12.2; os:MINGW64_NT-10.0-26300 3.6.12-50c44b7c.x86_64 x86_64; arch_bits:64; process_id:1243
[PASS] SET/GET/DEL round-trip ok, probe key removed
[PASS] no probe key left behind

RESULT: ALL CHECKS PASSED
```

> `verify.ps1` 为纯 ASCII 脚本：中文（U+52B3 U+52A8）用 PostgreSQL Unicode 转义 `U&'hello-\52b3\52a8'` 写入，并按 UTF-8 十六进制字节 `68656c6c6f2de58ab3e58aa8` 断言落库内容正确，避免受 PowerShell 5.1 脚本/参数代码页影响。

### 8.3 真实 Go 驱动探针（临时程序，运行后已删除）

环境：`. deploy\windows\env.ps1` 后 `go get github.com/jackc/pgx/v5@latest github.com/redis/go-redis/v9@latest`（模块经 `goproxy.cn` 下载成功，缓存于 `.tools\gopath\pkg\mod`；实际解析为 `pgx v5.13.0`、`go-redis v9.24.1`），连接串分别为 `postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable` 与 `Addr: "127.0.0.1:56379"`：

```
pgx     OK: db=laoji user=laoji version=PostgreSQL 17.12 on x86_64-windows
pgx     OK: tx write/read roundtrip (UTF-8) = 劳动-UTF8-ok, rolled back
pgx     OK: wrong password rejected
go-redis OK: PING -> PONG
go-redis OK: SET/GET roundtrip (UTF-8) = 劳动-UTF8-ok, key deleted
go-redis OK: redis_version:8.12.2
go-redis OK: process_id:485
GO PROBE: ALL PASSED
```

### 8.4 重启与持久化（22:32–22:34）

1. 预先写入：PG 临时库 `ljt_persist_probe` 表 `persist_t` 一行 `1 persist-across-restart`；Redis 键 `ljt:persist:probe` = `keep-across-restart`（TTL 3600）。
2. `stop-all.ps1`：`[redis] stopped gracefully`、`[pg] stopped gracefully`；随后 `Get-Process postgres,redis-server` 计数为 0，无 `LISTENING` 记录。
3. `start-all.ps1`：`[pg] started, listening on 127.0.0.1:55432`、`[redis] started, listening on 127.0.0.1:56379`，退出码 0。
4. 重启后读取：`pg-after-restart: 1 persist-across-restart`、Redis 返回 `keep-across-restart`。
5. 清理：`DEL ljt:persist:probe` 返回 1、`dropdb ljt_persist_probe`；现存非模板库仅 `laoji`、`laoji_qa`、`postgres`。

### 8.5 监听地址与隐藏窗口（重启后核查）

```
TCP    127.0.0.1:55432    0.0.0.0:0    LISTENING    50872
TCP    127.0.0.1:56379    0.0.0.0:0    LISTENING    49612
```

`Get-Process postgres,redis-server`：6 个 `postgres` 进程（路径 `P:\pgsql\bin\postgres.exe`）与 1 个 `redis-server`（路径 `F:\ai软件\.tools\redis\redis-server.exe`），`MainWindowHandle` 均为 `0`、`MainWindowTitle` 为空（无可见窗口）。

### 8.6 其他

- `go run` 在 `env.ps1` 环境下输出 `hello from go1.27.5 windows/amd64`。
- `deploy\start.ps1`（其他工作流维护）在本环境就绪后可直接调用 `env.ps1` + `start-all.ps1`。

## 9. 已知限制与排查

| 现象 | 原因与处理 |
|---|---|
| 重启/注销后连不上 55432、56379 | 服务与 `subst` 映射都不会自启；重新运行 `start-all.ps1` |
| `initdb` 报 `invalid byte sequence for encoding "UTF8": 0xc8 0xed` | 直接用含中文的路径调用了 PG 程序；改用脚本或 `P:\pgsql\bin\...`（见第 7 节） |
| `start-all.ps1` 报 `could not map an ASCII drive letter` | `P:`–`Z:` 全被占用；用 `subst` 查看并释放其中一个 |
| PowerShell 5.1 下 `redis-cli set k 中文` 读回乱码 | PowerShell 5.1 向原生程序传参按 ANSI 代码页转码（Git Bash 中 `psql -c "中文"` 也有类似问题）；这是客户端传参编码问题，不是服务端问题。中文/UTF-8 读写请用 Go 驱动（已验证）或在 PowerShell 中用 `psql`（已验证） |
| Redis 日志出现 `maxclients has been reduced` 警告 | MSYS2 运行时对文件句柄上限的限制，本地开发无影响 |
| 想把环境彻底重置 | `stop-all.ps1` 后删除 `.tools\data\pg` 与 `.tools\data\redis`（**会清空全部本地数据**），再 `start-all.ps1` |
| 手工取消盘符映射 | `subst P: /D`（先停止 PostgreSQL 更稳妥；下次运行脚本会自动重建） |
