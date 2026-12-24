# LaoJiTong local dev environment - start PostgreSQL + Redis (loopback only, hidden windows)
# Usage:  powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\start-all.ps1
# Idempotent: already-running services are left untouched.
# First run: creates .tools\data\pg (initdb), user laoji / password laoji_local, database laoji.

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Tools = $script:ToolsRoot

foreach ($d in @($Tools, (Join-Path $Tools "data"), (Join-Path $Tools "data\redis"), $script:LogsDir, $script:RunDir)) {
    if (-not (Test-Path $d)) { New-Item -ItemType Directory -Path $d -Force | Out-Null }
}

$failures = @()

# ---------------------------------------------------------------- PostgreSQL
Write-Host "[pg] checking $($script:PgHost):$($script:PgPort) ..."
$drive = Get-ToolsDrive
if (-not $drive) {
    $failures += "[pg] could not map an ASCII drive letter to .tools via subst (P..Z all busy?)"
} else {
    # All PostgreSQL binaries/data use the ASCII subst path (see common.ps1 for why)
    $pgBin  = "$drive\pgsql\bin"
    $pgData = "$drive\data\pg"
    $pgLog  = "$drive\logs\postgres.log"
    Write-Host "[pg] tools drive $drive -> $Tools"

    if (-not (Test-Path (Join-Path $pgBin "pg_ctl.exe"))) {
        $failures += "[pg] missing $pgBin\pg_ctl.exe"
    } else {
        if (Test-PortOpen $script:PgHost $script:PgPort) {
            Write-Host "[pg] already listening on $($script:PgHost):$($script:PgPort) (left untouched)"
        } else {
            if (-not (Test-Path (Join-Path $pgData "PG_VERSION"))) {
                Write-Host "[pg] first run: initdb into $pgData (user=$($script:PgUser), encoding=UTF8, locale=C)"
                $pwFile = Join-Path $script:RunDir "pgpw.tmp"
                [System.IO.File]::WriteAllText($pwFile, $script:PgPass)
                try {
                    $p = Start-Process -FilePath (Join-Path $pgBin "initdb.exe") `
                        -ArgumentList "-D `"$pgData`" -U $($script:PgUser) -E UTF8 --locale=C --auth-local=trust --auth-host=scram-sha-256 --pwfile=`"$drive\run\pgpw.tmp`"" `
                        -WindowStyle Hidden -PassThru -Wait `
                        -RedirectStandardOutput (Join-Path $script:LogsDir "pg-initdb.out.log") `
                        -RedirectStandardError  (Join-Path $script:LogsDir "pg-initdb.err.log")
                } finally {
                    Remove-Item $pwFile -Force -ErrorAction SilentlyContinue
                }
                if ($p.ExitCode -ne 0) {
                    $failures += "[pg] initdb failed (exit $($p.ExitCode)), see $($script:LogsDir)\pg-initdb.err.log"
                } else {
                    $extra = @"

# ---- laoji local dev overrides (appended by deploy/windows/start-all.ps1) ----
listen_addresses = '127.0.0.1'
port = 55432
max_connections = 100
password_encryption = scram-sha-256
logging_collector = off
log_destination = 'stderr'
log_min_messages = warning
timezone = 'Asia/Shanghai'
"@
                    Add-Content -Path "$pgData\postgresql.conf" -Value $extra -Encoding Ascii
                    Write-Host "[pg] initdb ok"
                }
            }
            if ($failures.Count -eq 0) {
                # NOTE: no -Wait and no output redirection here. pg_ctl's postmaster child would
                # keep inherited pipes open and Start-Process -Wait also waits for descendants.
                Write-Host "[pg] starting via pg_ctl (hidden) ..."
                Start-Process -FilePath (Join-Path $pgBin "pg_ctl.exe") `
                    -ArgumentList "start -D `"$pgData`" -l `"$pgLog`" -w -t 60" `
                    -WindowStyle Hidden | Out-Null
                if (-not (Wait-PortState $script:PgHost $script:PgPort $true 30)) {
                    $failures += "[pg] not listening after start; see $($script:LogsDir)\postgres.log"
                } else {
                    Write-Host "[pg] started, listening on $($script:PgHost):$($script:PgPort)"
                }
            }
        }
        # make sure database "laoji" exists (idempotent, also when PG was already running)
        if ($failures.Count -eq 0) {
            $env:PGPASSWORD = $script:PgPass
            $psql = Join-Path $pgBin "psql.exe"
            # An open socket can precede recovery completion. Require an actual query.
            $ready = $false
            $oldErrorPreference = $ErrorActionPreference
            try {
                $ErrorActionPreference = "Continue"
                $env:PGCONNECT_TIMEOUT = "2"
                for ($tryNo=0; $tryNo -lt 60; $tryNo++) {
                    $exists = & $psql -w -X -h $script:PgHost -p $script:PgPort -U $script:PgUser -d postgres -tAc "SELECT count(*) FROM pg_database WHERE datname='$($script:PgDb)'" 2>$null
                    if ($LASTEXITCODE -eq 0 -and "$exists".Trim() -match '^[01]$') { $ready = $true; break }
                    Start-Sleep -Milliseconds 500
                }
            } finally {
                $ErrorActionPreference = $oldErrorPreference
                Remove-Item Env:PGCONNECT_TIMEOUT -ErrorAction SilentlyContinue
            }
            if (-not $ready) {
                $failures += "[pg] could not query database catalog after startup"
            } elseif ("$exists".Trim() -ne "1") {
                Write-Host "[pg] creating database $($script:PgDb) ..."
                & (Join-Path $pgBin "createdb.exe") -h $script:PgHost -p $script:PgPort -U $script:PgUser $script:PgDb
                if ($LASTEXITCODE -ne 0) { $failures += "[pg] createdb failed (exit $LASTEXITCODE)" }
            } else {
                Write-Host "[pg] database '$($script:PgDb)' present"
            }
            Remove-Item Env:\PGPASSWORD -ErrorAction SilentlyContinue
        }
    }
}

# ---------------------------------------------------------------- Redis
Write-Host "[redis] checking $($script:RedisHost):$($script:RedisPort) ..."
if (Test-PortOpen $script:RedisHost $script:RedisPort) {
    Write-Host "[redis] already listening on $($script:RedisHost):$($script:RedisPort) (left untouched)"
} else {
    $conf = Join-Path $script:RedisDir "redis.local.conf"
    if (-not (Test-Path (Join-Path $script:RedisDir "redis-server.exe")) -or -not (Test-Path $conf)) {
        $failures += "[redis] missing redis-server.exe or redis.local.conf in $($script:RedisDir)"
    } else {
        Write-Host "[redis] starting redis-server (hidden) ..."
        $rp = Start-Process -FilePath (Join-Path $script:RedisDir "redis-server.exe") `
            -ArgumentList "redis.local.conf" -WorkingDirectory $script:RedisDir -WindowStyle Hidden -PassThru `
            -RedirectStandardOutput (Join-Path $script:LogsDir "redis.stdout.log") `
            -RedirectStandardError  (Join-Path $script:LogsDir "redis.stderr.log")
        Set-Content -Path (Join-Path $script:RunDir "redis.pid") -Value $rp.Id -Encoding Ascii
        if (-not (Wait-PortState $script:RedisHost $script:RedisPort $true 20)) {
            $failures += "[redis] not listening after start; see $($script:LogsDir)\redis.log and redis.stderr.log"
        } else {
            Write-Host "[redis] started, listening on $($script:RedisHost):$($script:RedisPort)"
        }
    }
}

# ---------------------------------------------------------------- summary
if ($failures.Count -gt 0) {
    Write-Host ""
    foreach ($f in $failures) { Write-Host "[FAIL] $f" }
    exit 1
}
Write-Host ""
Write-Host "[ok] PostgreSQL : postgres://$($script:PgUser):$($script:PgPass)@$($script:PgHost):$($script:PgPort)/$($script:PgDb)?sslmode=disable"
Write-Host "[ok] Redis      : redis://$($script:RedisHost):$($script:RedisPort)/0 (no password)"
exit 0
