$ErrorActionPreference="Stop"
$root=Split-Path $PSScriptRoot -Parent
foreach($name in @('web','mini','api')){
    $file=Join-Path $root ".tools\run\$name.pid"
    if(Test-Path -LiteralPath $file){
        $fields=(Get-Content -LiteralPath $file -First 1).Split(' ')
        $proc=Get-Process -Id $fields[0] -ErrorAction SilentlyContinue
        if($proc -and $proc.StartTime.Ticks -eq [long]$fields[1]){
            Stop-Process -Id $proc.Id
        }
        Remove-Item -LiteralPath $file
    }
}
Write-Host 'App processes started by deploy/start.ps1 stopped. Database and Redis remain available.'

