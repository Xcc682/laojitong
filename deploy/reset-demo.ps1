# Reset the local demo database `laoji` to the clean seed and restart the API on 18080.
# WARNING: destroys current demo data. Pass -Yes to confirm.
# Usage: powershell -NoProfile -ExecutionPolicy Bypass -File .\deploy\reset-demo.ps1 -Yes
param([switch]$Yes)
$ErrorActionPreference = "Stop"
if (-not $Yes) { throw "This clears the local demo database laoji. Re-run with -Yes to confirm." }
$root = Split-Path $PSScriptRoot -Parent
Set-Location -LiteralPath $root
. .\deploy\windows\env.ps1

# 1) Stop whichever process is listening on 18080 (demo API only)
$conn = Get-NetTCPConnection -State Listen -LocalPort 18080 -ErrorAction SilentlyContinue | Select-Object -First 1
if ($conn) {
  Stop-Process -Id $conn.OwningProcess -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 700
}

# 2) Drop and recreate the demo database using maintenance databases
$dropped = $false
foreach ($maint in @("postgres", "template1")) {
  & psql -w -h 127.0.0.1 -p 55432 -U laoji -d $maint -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS laoji WITH (FORCE);" 2>$null
  if ($LASTEXITCODE -eq 0) { $dropped = $true; break }
}
if (-not $dropped) { throw "Could not drop database laoji (is PostgreSQL running? run deploy\windows\start-all.ps1)" }
& createdb.exe -w -h 127.0.0.1 -p 55432 -U laoji laoji
if ($LASTEXITCODE -ne 0) { throw "createdb laoji failed" }

# 3) Start the API binary (creates schema + seed when DB is empty). Rebuild if sources are newer.
$bin = Join-Path $root "server\bin\laoji-api.exe"
$srcNewer = Get-ChildItem (Join-Path $root "server") -Recurse -Filter *.go | Where-Object { $_.FullName -notmatch '\\bin\\' -and $_.LastWriteTime -gt (Get-Item $bin).LastWriteTime } | Select-Object -First 1
if ($srcNewer -or -not (Test-Path $bin)) {
  Push-Location (Join-Path $root "server")
  try { & go.exe build -o $bin ./cmd/api; if ($LASTEXITCODE -ne 0) { throw "go build failed" } } finally { Pop-Location }
}
$logDir = Join-Path $root ".tools\logs"
$runDir = Join-Path $root ".tools\run"
New-Item -ItemType Directory -Force $logDir, $runDir | Out-Null
$proc = Start-Process -WindowStyle Hidden -PassThru -FilePath $bin -ArgumentList "serve" -WorkingDirectory (Join-Path $root "server") -RedirectStandardOutput (Join-Path $logDir "api.out.log") -RedirectStandardError (Join-Path $logDir "api.err.log")
Set-Content -LiteralPath (Join-Path $runDir "api.pid") -Value "$($proc.Id) $($proc.StartTime.Ticks)" -Encoding Ascii

# 4) Wait for health and show the crucial seed facts
for ($i = 0; $i -lt 40; $i++) {
  Start-Sleep -Milliseconds 400
  try {
    $h = Invoke-RestMethod "http://127.0.0.1:18080/api/v1/health" -TimeoutSec 2
    if ($h.ok) {
      Write-Host ("demo database reset; API pid=" + $proc.Id + " pg=" + $h.pg + " redis=" + $h.redis + " rule=" + $h.rule_version)
      exit 0
    }
  } catch {}
}
throw "Demo API did not become healthy. See .tools\logs\api.err.log"
