# LaoJiTong local dev environment - read-only status overview
# Usage:  powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\status.ps1

$ErrorActionPreference = "Continue"
. (Join-Path $PSScriptRoot "common.ps1")
$Tools = $script:ToolsRoot
$drive = Get-ToolsDrive
$pgBin = if ($drive) { "$drive\pgsql\bin" } else { $script:PgRealBin }

Write-Host "=== Tool versions ==="
if (Test-Path (Join-Path $Tools "go\bin\go.exe")) { Write-Host ("go      : " + (& (Join-Path $Tools "go\bin\go.exe") version)) } else { Write-Host "go      : MISSING" }
if (Test-Path (Join-Path $pgBin "postgres.exe")) { Write-Host ("postgres: " + (& (Join-Path $pgBin "postgres.exe") --version)) } else { Write-Host "postgres: MISSING" }
if (Test-Path (Join-Path $script:RedisDir "redis-server.exe")) {
    $v = & (Join-Path $script:RedisDir "redis-server.exe") --version 2>&1 | Select-Object -First 1
    Write-Host ("redis   : " + $v)
} else { Write-Host "redis   : MISSING" }
if ($drive) { Write-Host "pg drive: $drive -> $Tools" } else { Write-Host "pg drive: (not mapped)" }

Write-Host ""
Write-Host "=== Listening sockets (loopback only expected) ==="
foreach ($item in @(@("postgres", $script:PgPort), @("redis", $script:RedisPort))) {
    $name = $item[0]; $port = $item[1]
    $conns = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue
    if ($conns) {
        foreach ($c in $conns) {
            $proc = Get-Process -Id $c.OwningProcess -ErrorAction SilentlyContinue
            Write-Host ("{0,-8}: {1}:{2} LISTENING pid={3} ({4})" -f $name, $c.LocalAddress, $c.LocalPort, $c.OwningProcess, $proc.ProcessName)
        }
    } else {
        Write-Host ("{0,-8}: port {1} not listening" -f $name, $port)
    }
}

Write-Host ""
Write-Host "=== Service probes ==="
if (Test-PortOpen $script:PgHost $script:PgPort) {
    $env:PGPASSWORD = $script:PgPass
    if (Test-Path (Join-Path $pgBin "psql.exe")) {
        & (Join-Path $pgBin "psql.exe") -w -X -h $script:PgHost -p $script:PgPort -U $script:PgUser -d $script:PgDb -tAc "SELECT 'pg ok: ' || current_database() || ' / ' || current_user || ' / ' || host(inet_server_addr()) || ':' || inet_server_port() || ' / ' || split_part(version(), ',', 1)" 2>&1 | ForEach-Object { Write-Host $_ }
    }
    Remove-Item Env:\PGPASSWORD -ErrorAction SilentlyContinue
} else { Write-Host "pg : DOWN" }
if (Test-PortOpen $script:RedisHost $script:RedisPort) {
    $r = & (Join-Path $script:RedisDir "redis-cli.exe") -h $script:RedisHost -p $script:RedisPort ping 2>&1
    Write-Host ("redis: PING -> " + $r)
} else { Write-Host "redis: DOWN" }
exit 0
