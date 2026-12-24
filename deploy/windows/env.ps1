# LaoJiTong local dev environment (Windows / PowerShell 5.1+)
# Usage (dot-source into current session):
#   . .\deploy\windows\env.ps1
# Sets PATH and connection variables only for the current PowerShell process.
# Does NOT modify machine/user environment variables or the registry.

$script:DeployWinDir = $PSScriptRoot
$script:ProjectRoot  = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$script:ToolsRoot    = Join-Path $script:ProjectRoot ".tools"
$script:AMapLocal    = Join-Path $script:ToolsRoot "amap.local.ps1"

# --- Go (portable, .tools\go) ---
$env:GOROOT         = Join-Path $script:ToolsRoot "go"
$env:GOPATH         = Join-Path $script:ToolsRoot "gopath"
$env:GOMODCACHE     = Join-Path $env:GOPATH "pkg\mod"
$env:GOCACHE        = Join-Path $script:ToolsRoot "gocache"
$env:GOBIN          = Join-Path $env:GOPATH "bin"
$env:GOTOOLCHAIN    = "local"
$env:GOPROXY        = "https://goproxy.cn,https://mirrors.aliyun.com/goproxy/,direct"
$env:GOSUMDB        = "sum.golang.org"

# --- PATH for this process only ---
# Appended (not prepended) so pgsql\bin\python.exe does not shadow the system python.
# No system-wide PATH change is made.
foreach ($d in @(
    (Join-Path $script:ToolsRoot "go\bin"),
    (Join-Path $script:ToolsRoot "pgsql\bin"),
    (Join-Path $script:ToolsRoot "redis")
)) {
    if ($env:PATH -notlike "*$d*") { $env:PATH = "$env:PATH;$d" }
}

# --- PostgreSQL: postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable ---
$env:PGHOST     = "127.0.0.1"
$env:PGPORT     = "55432"
$env:PGUSER     = "laoji"
$env:PGPASSWORD = "laoji_local"
$env:PGDATABASE = "laoji"
$env:DATABASE_URL = "postgres://laoji:laoji_local@127.0.0.1:55432/laoji?sslmode=disable"
$env:PGSSLMODE  = "disable"

# --- Redis: 127.0.0.1:56379, no password ---
$env:REDIS_ADDR = "127.0.0.1:56379"
$env:REDIS_URL  = "redis://127.0.0.1:56379/0"
$env:REDISCLI_AUTH = $null

Write-Host "[env] GOROOT=$env:GOROOT"
Write-Host "[env] DATABASE_URL=$env:DATABASE_URL"
Write-Host "[env] REDIS_ADDR=$env:REDIS_ADDR"

# --- Optional: local AMap keys (kept in .tools\amap.local.ps1, never packaged) ---
# Sets LJT_AMAP_JS_KEY (browser map SDK), LJT_AMAP_WEB_KEY (server-side search/regeo proxy only),
# and LJT_AMAP_SECURITY_CODE (injected only by the server-side /_AMapService proxy).
$ljtAmapPath = Join-Path $script:ToolsRoot "amap.local.ps1"
if (Test-Path -LiteralPath $ljtAmapPath) { . $ljtAmapPath }
