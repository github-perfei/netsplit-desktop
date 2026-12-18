param(
    [switch]$RestartRunning,
    [switch]$PackageShare
)

$ErrorActionPreference = 'Stop'
$ProjectDir = $PSScriptRoot
$GoCmd = Get-Command go -ErrorAction SilentlyContinue
$GoExe = if ($GoCmd) { $GoCmd.Source } else { 'D:\UID01812\software\go\bin\go.exe' }
if (-not (Test-Path $GoExe)) {
    throw 'Go compiler not found in PATH or D:\UID01812\software\go\bin\go.exe'
}

$DistDir = Join-Path $ProjectDir 'dist'
New-Item -ItemType Directory -Force -Path $DistDir | Out-Null
$OutExe = Join-Path $DistDir 'NetSplit.exe'
$TmpExe = Join-Path $DistDir 'NetSplit.tmp.exe'

$IcoPath = Join-Path $ProjectDir 'assets\netsplit.ico'
$ManifestPath = Join-Path $ProjectDir 'assets\netsplit.manifest'
$SysoPath = Join-Path $ProjectDir 'cmd\netsplit\rsrc_windows_amd64.syso'

$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
if (-not $env:GOPROXY) { $env:GOPROXY = 'https://goproxy.cn,direct' }

Push-Location $ProjectDir
try {
    if ((Test-Path $IcoPath) -or (Test-Path $ManifestPath)) {
        $needSyso = -not (Test-Path $SysoPath)
        if (-not $needSyso -and (Test-Path $IcoPath) -and ((Get-Item $IcoPath).LastWriteTime -gt (Get-Item $SysoPath).LastWriteTime)) {
            $needSyso = $true
        }
        if (-not $needSyso -and (Test-Path $ManifestPath) -and ((Get-Item $ManifestPath).LastWriteTime -gt (Get-Item $SysoPath).LastWriteTime)) {
            $needSyso = $true
        }
        if ($needSyso) {
            Write-Output 'Embedding icon & High-DPI manifest resource (.syso)...'
            $rsrcArgs = @('run', 'github.com/akavel/rsrc@v0.10.2', '-arch', 'amd64')
            if (Test-Path $IcoPath) { $rsrcArgs += @('-ico', $IcoPath) }
            if (Test-Path $ManifestPath) { $rsrcArgs += @('-manifest', $ManifestPath) }
            $rsrcArgs += @('-o', $SysoPath)
            & $GoExe @rsrcArgs
            if ($LASTEXITCODE -ne 0) { throw 'Failed to generate .syso resource' }
        }
    }

    Write-Output 'Building NetSplit.exe (CGO_ENABLED=0)...'
    & $GoExe build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui' -o $TmpExe ./cmd/netsplit
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }

    $wasRunning = @(Get-Process -Name 'NetSplit' -ErrorAction SilentlyContinue).Count -gt 0
    if ($wasRunning) {
        if ($RestartRunning) {
            Get-Process -Name 'NetSplit' -ErrorAction SilentlyContinue | Stop-Process -Force
            Start-Sleep -Milliseconds 400
        } else {
            Remove-Item $TmpExe -Force -ErrorAction SilentlyContinue
            throw 'NetSplit.exe is currently running. Close it from the tray or re-run with -RestartRunning.'
        }
    }

    Move-Item -Path $TmpExe -Destination $OutExe -Force

    $DistCfg = Join-Path $DistDir 'config.json'
    $SrcCfg = Join-Path $ProjectDir 'config.json'
    if (-not (Test-Path $DistCfg)) {
        Copy-Item $SrcCfg $DistCfg
    }

    $sizeMB = [Math]::Round((Get-Item $OutExe).Length / 1MB, 2)
    Write-Output "Build succeeded: $OutExe ($sizeMB MB)"

    if ($RestartRunning -and $wasRunning) {
        (New-Object -ComObject Shell.Application).ShellExecute($OutExe, '--minimized', $DistDir, '', 1)
        Write-Output 'Restarted NetSplit.exe (--minimized).'
    }

    if ($PackageShare) {
        $ShareDir = Join-Path $DistDir 'share_staging'
        if (Test-Path $ShareDir) { Remove-Item $ShareDir -Recurse -Force }
        New-Item -ItemType Directory -Force -Path $ShareDir | Out-Null
        Copy-Item $OutExe (Join-Path $ShareDir 'NetSplit.exe')

        # Build a clean shareable config (sanitize personal paths and specific company domain list)
        $cfgObj = Get-Content $SrcCfg -Raw -Encoding UTF8 | ConvertFrom-Json
        $cfgObj.egress.company_wifi_ssid = 'office'
        $cfgObj.networks.company.ssid = 'office'
        $cfgObj.networks.company.profiles = @('office')
        $cfgObj.networks.hotspot.ssid = 'MyHotspot'
        $cfgObj.networks.hotspot.profiles = @('MyHotspot')
        $cfgObj.routing.strict_company_domains = @('local', 'feishu.cn', 'feishuapp.cn', 'feishucdn.com', 'larkoffice.com', 'feishu.net')
        $cfgObj.custom_apps = @(
            [PSCustomObject]@{
                id = 'chrome'
                name = 'Chrome (分流专窗)'
                exe_path = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
                mode = 'chromium'
                isolated_profile = $true
                extra_args = ''
            }
        )
        ($cfgObj | ConvertTo-Json -Depth 10) | Set-Content (Join-Path $ShareDir 'config.json') -Encoding UTF8
        Copy-Item (Join-Path $ProjectDir 'README.md') (Join-Path $ShareDir 'README.md')

        $ZipPath = Join-Path $DistDir 'NetSplit-Portable-win64.zip'
        if (Test-Path $ZipPath) { Remove-Item $ZipPath -Force }
        Compress-Archive -Path "$ShareDir\*" -DestinationPath $ZipPath -Force
        Remove-Item $ShareDir -Recurse -Force
        Write-Output "Shareable package created: $ZipPath"
    }
} finally {
    Pop-Location
}
