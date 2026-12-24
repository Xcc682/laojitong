# Runs a disposable *new* database on every invocation, never drops an existing one.
param([ValidateSet('19276','19277','19278','19279','19280')][string]$Port='19276',[string]$RunId=(Get-Date -Format 'yyyyMMddHHmmss'))
$ErrorActionPreference="Stop"
if($RunId -notmatch '^[0-9]{14}$'){throw 'Run id must be a 14-digit timestamp'}
$root=Split-Path $PSScriptRoot -Parent
Set-Location -LiteralPath $root
. .\deploy\windows\env.ps1
if(Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue){throw 'QA port already in use'}
$bin=Join-Path $root ".tools\run\qa-api-$Port.exe"
Push-Location server
try{
go.exe build -o $bin ./cmd/api
if($LASTEXITCODE){throw 'QA build failed'}
} finally {Pop-Location}
$db="laoji_qa_$RunId"
createdb.exe -w $db
if($LASTEXITCODE){throw 'QA database creation failed'}
$env:LJT_ADDR="127.0.0.1:$Port"
$env:LJT_DATABASE_URL="postgres://laoji:laoji_local@127.0.0.1:55432/$($db)?sslmode=disable"
$env:LJT_REDIS_PREFIX="qa:$($RunId):"
$env:LJT_REDIS_DB='12'
$p=Start-Process -FilePath $bin -WindowStyle Hidden -PassThru -WorkingDirectory "$root\server" -RedirectStandardError "$root\.tools\logs\qa-$RunId.err.log" -RedirectStandardOutput "$root\.tools\logs\qa-$RunId.out.log"
Write-Host "PID $($p.Id) on $env:LJT_ADDR database $db"
for($i=0;$i -lt 25;$i++){
  if($p.HasExited){Get-Content "$root\.tools\logs\qa-$RunId.err.log" -Tail 15;throw 'Server exited'}
  try{if((Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction Stop).OwningProcess -ne $p.Id){throw 'Wrong listener'};Invoke-RestMethod http://127.0.0.1:$Port/api/v1/health -TimeoutSec 2;exit 0}catch{Start-Sleep -Milliseconds 400}
}
throw 'QA did not start'
