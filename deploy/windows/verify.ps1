# LaoJiTong local dev environment - functional verification (safe, leaves no data behind)
# Usage:  powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\windows\verify.ps1
# Exit code 0 = all checks passed.

$ErrorActionPreference = "Continue"
. (Join-Path $PSScriptRoot "common.ps1")
$drive = Get-ToolsDrive
$pgBin = if ($drive) { "$drive\pgsql\bin" } else { $script:PgRealBin }
$PgHost = $script:PgHost; $PgPort = $script:PgPort; $PgUser = $script:PgUser; $PgPass = $script:PgPass; $PgDb = $script:PgDb
$RedisHost = $script:RedisHost; $RedisPort = $script:RedisPort

$script:failed = 0
function Pass([string]$m) { Write-Host ("[PASS] " + $m) }
function Fail([string]$m) { Write-Host ("[FAIL] " + $m); $script:failed++ }

Write-Host "=== PostgreSQL  ($PgHost`:$PgPort, db=$PgDb, user=$PgUser) ==="
$psql = Join-Path $pgBin "psql.exe"
if (-not (Test-Path $psql)) {
    Fail "psql.exe not found at $psql"
} else {
    # 1) wrong password must be rejected over TCP (proves scram auth is on)
    $env:PGPASSWORD = "definitely-wrong-password"
    $bad = & $psql -w -X -h $PgHost -p $PgPort -U $PgUser -d $PgDb -tAc "SELECT 1" 2>&1
    if ($LASTEXITCODE -ne 0) { Pass "TCP login with wrong password rejected (scram-sha-256 enforced)" }
    else { Fail "wrong password was accepted - pg_hba is not enforcing scram-sha-256" }

    # 2) correct credentials: server identity
    $env:PGPASSWORD = $PgPass
    $q1 = & $psql -w -X -h $PgHost -p $PgPort -U $PgUser -d $PgDb -tAc "SELECT current_database() || ' | ' || current_user || ' | ' || host(inet_server_addr()) || ':' || inet_server_port() || ' | ' || split_part(version(), ',', 1)" 2>&1
    if ($LASTEXITCODE -eq 0) {
        $line = ("$q1").Trim()
        Pass "connect + identity: $line"
        if ($line -match [regex]::Escape("127.0.0.1:$PgPort")) { Pass "server reports loopback 127.0.0.1:$PgPort" } else { Fail "unexpected server address: $line" }
    } else {
        Fail "connect failed: $q1"
    }

    # 3) write / read round-trip inside a transaction that is rolled back (nothing persists).
    #    This script is pure ASCII; the two CJK code points U+52B3 U+52A8 are written with a
    #    PostgreSQL Unicode escape (U&'...\52b3\52a8') and the stored UTF-8 bytes are checked
    #    explicitly as hex 68 65 6c 6c 6f 2d e5 8a b3 e5 8a a8 ("hello-" + U+52B3 + U+52A8).
    $q2 = & $psql -w -X -v ON_ERROR_STOP=1 -h $PgHost -p $PgPort -U $PgUser -d $PgDb -tAc "BEGIN; CREATE TABLE _ljt_probe(id serial primary key, note text); INSERT INTO _ljt_probe(note) VALUES (U&'hello-\52b3\52a8'); SELECT 'rows=' || count(*) || ' chars=' || char_length(max(note)) || ' utf8hex=' || encode(convert_to(max(note), 'UTF8'), 'hex') FROM _ljt_probe; ROLLBACK;" 2>&1
    $probeLine = (("$q2" | Where-Object { $_ -match 'rows=' }) -join ' ').Trim()
    if ($LASTEXITCODE -eq 0 -and ("$q2" -match "rows=1 chars=8 utf8hex=68656c6c6f2de58ab3e58aa8")) { Pass "transactional write/read round-trip, UTF-8 bytes verified: $probeLine" }
    else { Fail "write/read round-trip failed: $q2" }

    # 4) confirm the probe table did not persist
    $q3 = & $psql -w -X -h $PgHost -p $PgPort -U $PgUser -d $PgDb -tAc "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename='_ljt_probe'" 2>&1
    if (("$q3").Trim() -eq "0") { Pass "no probe table left behind" } else { Fail "probe table persisted: $q3" }
    Remove-Item Env:\PGPASSWORD -ErrorAction SilentlyContinue
}

Write-Host ""
Write-Host "=== Redis  ($RedisHost`:$RedisPort, no password) ==="
$cli = Join-Path $script:RedisDir "redis-cli.exe"
if (-not (Test-Path $cli)) {
    Fail "redis-cli.exe not found at $cli"
} else {
    $pong = & $cli -h $RedisHost -p $RedisPort ping 2>&1
    if (("$pong").Trim() -eq "PONG") { Pass "PING -> PONG (no auth required)" } else { Fail "PING -> $pong" }

    $ver = & $cli -h $RedisHost -p $RedisPort info server 2>&1 | Where-Object { $_ -match '^(redis_version|os|arch_bits|process_id):' }
    if ($ver) { Pass ("INFO server: " + (($ver | ForEach-Object { $_.Trim() }) -join '; ')) }

    # ASCII-only value here: Windows PowerShell 5.1 passes native argv in the ANSI code page,
    # so non-ASCII argv through redis-cli.exe is not a reliable server test (see ENVIRONMENT.md:
    # UTF-8 round-trip is covered by the Go pgx / go-redis probe).
    $key = "ljt:verify:probe"
    $set = & $cli -h $RedisHost -p $RedisPort set $key "ok-ljt-probe" EX 30 2>&1
    $get = & $cli -h $RedisHost -p $RedisPort --raw get $key 2>&1
    $del = & $cli -h $RedisHost -p $RedisPort del $key 2>&1
    if (("$set").Trim() -eq "OK" -and ("$get").Trim() -eq "ok-ljt-probe" -and ("$del").Trim() -eq "1") {
        Pass "SET/GET/DEL round-trip ok, probe key removed"
    } else { Fail "SET/GET/DEL round-trip failed: set=$set get=$get del=$del" }

    $exists = & $cli -h $RedisHost -p $RedisPort exists $key 2>&1
    if (("$exists").Trim() -eq "0") { Pass "no probe key left behind" } else { Fail "probe key still exists" }
}

Write-Host ""
if ($script:failed -eq 0) { Write-Host "RESULT: ALL CHECKS PASSED"; exit 0 }
Write-Host "RESULT: $($script:failed) CHECK(S) FAILED"; exit 1
