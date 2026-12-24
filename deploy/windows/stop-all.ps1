# LaoJiTong local dev environment - stop Redis + PostgreSQL (graceful, data preserved)
# Usage:  powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\stop-all.ps1

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Tools = $script:ToolsRoot
$RedisDir = $script:RedisDir

# ---------------------------------------------------------------- Redis (graceful SHUTDOWN SAVE)
if (-not (Test-PortOpen $script:RedisHost $script:RedisPort)) {
    Write-Host "[redis] not running"
} else {
    $cli = Join-Path $RedisDir "redis-cli.exe"
    if (Test-Path $cli) {
        & $cli -h $script:RedisHost -p $script:RedisPort shutdown save 2>&1 | Out-Null
    }
    if (Wait-PortState $script:RedisHost $script:RedisPort $false 15) {
        Write-Host "[redis] stopped gracefully (data saved in .tools\data\redis)"
    } else {
        # fallback: stop only a redis-server.exe that lives in .tools\redis
        $conn = Get-NetTCPConnection -LocalPort $script:RedisPort -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($conn) {
            $proc = Get-Process -Id $conn.OwningProcess -ErrorAction SilentlyContinue
            if ($proc -and $proc.Path -and ($proc.Path.StartsWith($RedisDir, [System.StringComparison]::OrdinalIgnoreCase))) {
                Stop-Process -Id $proc.Id -Force
                Write-Host "[redis] forced stop of $($proc.Path) (pid $($proc.Id))"
            } else {
                Write-Host "[redis] WARN port $($script:RedisPort) owned by unexpected process; not touching it"
            }
        }
    }
    Remove-Item (Join-Path $script:RunDir "redis.pid") -Force -ErrorAction SilentlyContinue
}

# ---------------------------------------------------------------- PostgreSQL (fast shutdown)
$drive = Get-ToolsDrive
$pgBin = if ($drive) { "$drive\pgsql\bin" } else { $script:PgRealBin }
$pgDataReal = Join-Path $Tools "data\pg"
if (-not (Test-Path (Join-Path $pgDataReal "postmaster.pid"))) {
    Write-Host "[pg] not running"
} else {
    $pgData = if ($drive) { "$drive\data\pg" } else { $pgDataReal }
    Start-Process -FilePath (Join-Path $pgBin "pg_ctl.exe") `
        -ArgumentList "stop -D `"$pgData`" -m fast -w -t 60" `
        -WindowStyle Hidden | Out-Null
    if (Wait-PortState $script:PgHost $script:PgPort $false 30) {
        Write-Host "[pg] stopped gracefully (data preserved in .tools\data\pg)"
    } else {
        Write-Host "[pg] WARN port $($script:PgPort) still open after pg_ctl stop; see $($script:LogsDir)\postgres.log"
    }
}
exit 0
