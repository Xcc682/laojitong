# Local demo. Environment variables are scoped to this process tree.
$ErrorActionPreference="Stop"
$root=Split-Path $PSScriptRoot -Parent
Set-Location -LiteralPath $root
$state=Join-Path $root ".tools\run"
$log=Join-Path $root ".tools\logs"
New-Item -ItemType Directory -Force $state,$log | Out-Null
if(Test-Path ".tools\go\bin\go.exe"){
    . ".\deploy\windows\env.ps1"
    & ".\deploy\windows\start-all.ps1"
    if ($LASTEXITCODE -ne 0) { throw "Database startup failed" }
}
function Test-LaojiService([int]$port) {
    $tcp=New-Object Net.Sockets.TcpClient
    try { $tcp.Connect("127.0.0.1",$port); return $true } catch { return $false } finally { $tcp.Dispose() }
}
function Start-LaojiService($name,$dir,$program,$arguments,$port) {
    if(Test-LaojiService $port){Write-Host "Port $port is already listening, leaving it untouched.";return}
    $proc=Start-Process -WindowStyle Hidden -PassThru -FilePath $program -ArgumentList $arguments -WorkingDirectory $dir -RedirectStandardOutput "$log\$name.out.log" -RedirectStandardError "$log\$name.err.log"
    Set-Content -LiteralPath "$state\$name.pid" -Value "$($proc.Id) $($proc.StartTime.Ticks)" -Encoding Ascii
    for($i=0;$i -lt 75;$i++){
        if(Test-LaojiService $port){ return }
        if($proc.HasExited){break}
        Start-Sleep -Milliseconds 400
    }
    throw "Could not start $name. See $log\$name.err.log"
}
$node=(Get-Command node.exe).Source
foreach($name in @('web','mini')){
    Push-Location $name
    try{
        if(!(Test-Path 'node_modules/.bin/vite.cmd')){
            npm.cmd ci --legacy-peer-deps --no-audit --no-fund
            if($LASTEXITCODE){throw "npm ci failed: $name"}
        }
    }finally{Pop-Location}
}
if(!(Test-LaojiService 18080)){
    Push-Location server
    try{
        go.exe build -o "$state\laoji.exe" ./cmd/api
        if($LASTEXITCODE){throw "Go build failed"}
    }finally{Pop-Location}
    Start-LaojiService 'api' "$root\server" "$state\laoji.exe" @("serve") 18080
}
$health=Invoke-RestMethod -Uri 'http://127.0.0.1:18080/api/v1/health' -TimeoutSec 8
Write-Host ($health | ConvertTo-Json -Compress)
Start-LaojiService 'web' "$root\web" $node @('node_modules/vite/bin/vite.js') 5186
Start-LaojiService 'mini' "$root\mini" $node @('node_modules/@dcloudio/vite-plugin-uni/bin/uni.js','-p','h5','--host','127.0.0.1') 5187
Write-Host 'Web     http://127.0.0.1:5186/'
Write-Host 'Student http://127.0.0.1:5187/'

