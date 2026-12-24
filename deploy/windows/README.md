# Windows 本机开发环境脚本

面向 Windows PowerShell 5.1（无需管理员权限）。脚本本身仅含 ASCII 字符，避免 PowerShell 5.1 把无 BOM 的 UTF-8 脚本按 ANSI 解析。

> 完整的环境说明、下载来源、校验值与验证证据见 [../ENVIRONMENT.md](../ENVIRONMENT.md)。

## 常用命令

在项目根目录 `F:\ai软件` 下执行：

```powershell
# 启动 PostgreSQL + Redis（首次运行会自动 initdb、建用户、建库；可重复执行）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\start-all.ps1

# 查看版本、监听端口、连通性
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\status.ps1

# 功能验证（错误密码被拒、查询、事务写入回滚、Redis PING/SET/GET/DEL，不留残留数据）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\verify.ps1

# 优雅停止（Redis SHUTDOWN SAVE、PostgreSQL fast shutdown，数据保留）
powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\stop-all.ps1

# 在当前 PowerShell 会话里加载 go / psql / redis-cli 与环境变量（仅影响当前进程）
. .\deploy\windows\env.ps1
```

## 连接信息

| 服务 | 地址 | 凭据 |
|---|---|---|
| PostgreSQL | `127.0.0.1:55432` | `postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable` |
| Redis | `127.0.0.1:56379` | 无密码，`redis://127.0.0.1:56379/0` |

加载 `env.ps1` 后可直接使用：

```powershell
go version                      # go1.27.5 windows/amd64（.tools\go\bin\go.exe）
psql                            # 使用 PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE
redis-cli ping                  # -> PONG
```

## 脚本清单

| 文件 | 作用 |
|---|---|
| `common.ps1` | 被其他脚本 dot-source：路径、端口、账号常量，端口探测，`Get-ToolsDrive`（维护 ASCII 盘符映射） |
| `env.ps1` | 仅当前进程生效：`GOROOT/GOPATH/GOMODCACHE/GOCACHE/GOBIN/GOTOOLCHAIN/GOPROXY/GOSUMDB`、追加 `PATH`、`PG*`、`DATABASE_URL`、`REDIS_ADDR/REDIS_URL`；末尾加载可选的 `.toolsamap.local.ps1`（`LJT_AMAP_JS_KEY`、`LJT_AMAP_WEB_KEY`、`LJT_AMAP_SECURITY_CODE`，本机私有，不随包分发；三者缺一时地图降级） |
| `start-all.ps1` | 幂等启动 PostgreSQL 与 Redis；首次运行时 `initdb`（UTF8、locale=C、scram-sha-256）并写入回环专用配置、建库 `laoji` |
| `stop-all.ps1` | 优雅停止两服务；仅会停止 `.tools\redis\redis-server.exe`，不碰其他进程 |
| `status.ps1` | 只读状态：版本、监听地址与 PID、`SELECT` 探针、`PING` |
| `verify.ps1` | 功能验证，全部通过退出码 0；探针均回滚/删除，不留数据 |

> `deploy/start.ps1`、`deploy/stop.ps1` 由其他工作流维护，它们会调用本目录的 `env.ps1` 与 `start-all.ps1`。

## 数据与日志位置

| 内容 | 路径 |
|---|---|
| PostgreSQL 数据目录 | `.tools\data\pg` |
| Redis 数据（AOF + RDB） | `.tools\data\redis` |
| 日志 | `.tools\logs\postgres.log`、`.tools\logs\redis.log`、`.tools\logs\redis.stderr.log` 等 |
| Redis 运行配置 | `.tools\redis\redis.local.conf` |
| 运行期小文件 | `.tools\run\redis.pid` |

`.tools/` 下已有 `.gitignore`（`*`），整个目录不提交。

## 注意事项

- **服务不会开机自启**：未注册任何 Windows 服务或计划任务；重启/注销后重新运行 `start-all.ps1` 即可。
- **ASCII 盘符 `P:`**：PostgreSQL 的 Windows 程序不能从含中文的路径运行 `initdb`，脚本用 `subst P: F:\ai软件\.tools` 做会话级盘符映射（不写文件、不改注册表、不需管理员）。`start-all.ps1` / `status.ps1` 会自动探测或重建（P..Z 取首个可用盘符）。若需手工移除：`subst P: /D`。
- **从零重置**（会清空本地数据，谨慎）：先 `stop-all.ps1`，再删除 `.tools\data\pg` 与 `.tools\data\redis`，然后 `start-all.ps1`。
- `redis-cli` 传入非 ASCII 参数在 PowerShell 5.1 / Git Bash 下有代码页问题，中文读写验证请用 Go 驱动或 `psql`（`psql` 在 PowerShell 中传中文参正常）。`verify.ps1` 的 Redis 探针故意只用 ASCII。
