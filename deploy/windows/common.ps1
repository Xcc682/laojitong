# LaoJiTong local dev environment - shared helpers (dot-sourced by the other scripts)
# ASCII-only on purpose: Windows PowerShell 5.1 reads BOM-less .ps1 as ANSI.

$script:DeployWinDir = $PSScriptRoot
$script:ProjectRoot  = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$script:ToolsRoot    = Join-Path $script:ProjectRoot ".tools"
$script:LogsDir      = Join-Path $script:ToolsRoot "logs"
$script:RunDir       = Join-Path $script:ToolsRoot "run"
$script:RedisDir     = Join-Path $script:ToolsRoot "redis"
$script:PgRealBin    = Join-Path $script:ToolsRoot "pgsql\bin"

$script:PgHost = "127.0.0.1"; $script:PgPort = 55432; $script:PgUser = "laoji"; $script:PgPass = "laoji_local"; $script:PgDb = "laoji"
$script:RedisHost = "127.0.0.1"; $script:RedisPort = 56379

function Test-PortOpen {
    param([string]$h, [int]$p)
    $c = New-Object System.Net.Sockets.TcpClient
    try {
        $ar = $c.BeginConnect($h, $p, $null, $null)
        if ($ar.AsyncWaitHandle.WaitOne(500) -and $c.Connected) { return $true }
        return $false
    } catch { return $false } finally { $c.Close() }
}

function Wait-PortState {
    param([string]$h, [int]$p, [bool]$wantOpen, [int]$timeoutSec)
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    while ((Get-Date) -lt $deadline) {
        if ((Test-PortOpen $h $p) -eq $wantOpen) { return $true }
        Start-Sleep -Milliseconds 300
    }
    return $false
}

# PostgreSQL's Windows binaries cannot run initdb from a program path that contains
# non-ASCII characters (the project path contains Chinese: F:\ai...). Windows 8.3 short
# names are disabled on this volume, so we expose .tools through a session-local
# `subst` drive letter (e.g. P:) that is ASCII-only. `subst` is per logon session:
# it writes no files, needs no admin rights and disappears on logoff / reboot.
# Ensure-ToolsDrive re-creates it on demand and returns "P:" (or $null on failure).
function Get-ToolsDrive {
    if ($script:ToolsDrive) { return $script:ToolsDrive }
    if (-not (Test-Path (Join-Path $script:ToolsRoot "pgsql\bin\postgres.exe"))) { return $null }
    $want = $script:ToolsRoot.TrimEnd('\')

    # Probe letters P..Z:
    #  - if X:\pgsql\bin\postgres.exe + X:\redis\redis-server.exe exist, X: already maps our .tools tree
    #  - else if X:\ is unused, map it with subst and probe again
    foreach ($l in @('P','Q','R','S','T','U','V','W','X','Y','Z')) {
        $d = "${l}:"
        $probe = "$d\pgsql\bin\postgres.exe"
        if (Test-Path $probe) {
            if ((Test-Path "$d\redis\redis-server.exe") -and (Test-Path "$d\pgsql\share")) {
                $script:ToolsDrive = $d
                return $d
            }
            continue
        }
        if (-not (Test-Path ($d + "\"))) {
            & subst.exe $d $want | Out-Null
            Start-Sleep -Milliseconds 250
            if (Test-Path $probe) { $script:ToolsDrive = $d; return $d }
        }
    }
    return $null
}
