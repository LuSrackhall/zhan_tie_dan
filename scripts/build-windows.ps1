# 在 Windows 本机构建「凭证助手」客户端单文件 exe（Wails v3）。
#
# 等价于在仓库根目录执行 `wails3 task build`：Windows 上走 build/windows/Taskfile.yml
# 的 windows:build（go mod tidy → npm ci（首次）→ npm run build → go build -tags production）。
# 本脚本在此之上提供：构建依赖逐项检查、wails3 CLI 缺失时自动安装、产物 SHA256，
# 以及可选的 -SmokeTest（headless 启动产物并请求手机入口，验证 exe 可运行）。
#
# 构建依赖（脚本会给出具体缺失项与安装提示）：
#   - Go 1.26+（go.mod 声明）
#   - Node.js 20.19+/22.12+（含 npm，Vite 8 要求）
#   - gcc（windows:build 以 CGO_ENABLED=1 构建；MSYS2 或 w64devkit 均可）
#   - wails3 CLI（缺失时默认 `go install` 到 GOPATH/bin，可用 -NoToolBootstrap 关闭）
# WebView2 运行时只在「运行」产物时需要，构建不依赖；缺失时仅告警。
#
# 示例：
#   powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1
#   powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1 -SmokeTest
#   powershell -ExecutionPolicy Bypass -File scripts/build-windows.ps1 -Dev -Output bin/zhan-tie-dan-dev
[CmdletBinding()]
param(
    # 产物路径（不含 .exe），默认 bin/zhan-tie-dan；相对路径基于仓库根目录。
    [string]$Output = "",
    # 构建开发版（DEV=true：不带 production 标签，便于排查）。
    [switch]$Dev,
    # 构建后用 -headless 启动产物并请求 /m/，验证 exe 可运行。
    [switch]$SmokeTest,
    # wails3 CLI 缺失时不自动 go install，只报错提示。
    [switch]$NoToolBootstrap
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$RepoRoot = Split-Path -Parent $PSScriptRoot

function Write-Step([string]$Message) {
    Write-Host ""
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Write-Warn([string]$Message) {
    Write-Host "警告：$Message" -ForegroundColor Yellow
}

function Fail([string]$Message) {
    Write-Host "错误：$Message" -ForegroundColor Red
    exit 1
}

# 取命令输出的首行（版本串）；命令不存在或失败时返回 $null。
function Get-VersionLine([string]$Exe, [string[]]$ArgList) {
    $output = & $Exe @ArgList 2>$null
    if ($LASTEXITCODE -ne 0) {
        return $null
    }
    return ($output | Select-Object -First 1)
}

function Get-WebView2Version {
    # WebView2 Evergreen Runtime 的产品 GUID（Edge 独立于本产品）。
    $guid = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
    $paths = @(
        "HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\$guid",
        "HKLM:\SOFTWARE\Microsoft\EdgeUpdate\Clients\$guid",
        "HKCU:\SOFTWARE\Microsoft\EdgeUpdate\Clients\$guid"
    )
    foreach ($path in $paths) {
        try {
            $item = Get-ItemProperty -Path $path -ErrorAction Stop
        } catch {
            continue
        }
        $prop = $item.PSObject.Properties["pv"]
        if ($prop -and $prop.Value) {
            return [string]$prop.Value
        }
    }
    return $null
}

# ---------------------------------------------------------------------------
Write-Step "检查构建依赖"

if ($env:OS -ne "Windows_NT") {
    Fail "本脚本用于 Windows 本机构建（Wails 的 windows 目标需要 Windows 工具链）。当前系统：$([System.Environment]::OSVersion.VersionString)"
}

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Fail "未找到 go。请安装 Go 1.26+（https://go.dev/dl/）后重新打开终端。"
}
$goLine = Get-VersionLine "go" @("version")
if ($goLine -notmatch "go(\d+\.\d+)") {
    Fail "无法解析 go version 输出：$goLine"
}
$goVersion = [version]$Matches[1]
if ($goVersion -lt [version]"1.26") {
    Fail "Go 版本过低（当前 go$goVersion，go.mod 要求 1.26+）。请升级 Go 后重试。"
}
Write-Host "go $goVersion"

if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
    Fail "未找到 node。请安装 Node.js 20.19+ 或 22.12+（Vite 8 要求，https://nodejs.org/）后重新打开终端。"
}
$nodeLine = Get-VersionLine "node" @("--version")
if ($nodeLine -notmatch "v(\d+\.\d+\.\d+)") {
    Fail "无法解析 node --version 输出：$nodeLine"
}
$nodeVersion = [version]$Matches[1]
# 与 Vite 8 的 engines 一致：^20.19.0 || >=22.12.0（21.x 等奇数版本不受支持）。
$nodeOk = ($nodeVersion -ge [version]"22.12.0") -or (($nodeVersion.Major -eq 20) -and ($nodeVersion -ge [version]"20.19.0"))
if (-not $nodeOk) {
    Fail "Node.js 版本不支持（当前 v$nodeVersion，Vite 8 需要 20.19+ 或 22.12+）。请安装 LTS 版本后重试。"
}
if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
    Fail "未找到 npm（随 Node.js 安装）。请检查 Node.js 安装是否完整。"
}
Write-Host "node v$nodeVersion"

if (-not (Get-Command gcc -ErrorAction SilentlyContinue)) {
    Fail "未找到 gcc。windows:build 以 CGO_ENABLED=1 编译，请安装 MSYS2（https://www.msys2.org/）或 w64devkit，并把 gcc 加入 PATH 后重试。"
}
$gccLine = Get-VersionLine "gcc" @("--version")
Write-Host "gcc：$gccLine"

# wails3 CLI：优先 PATH；缺失时按 go.mod 的 wails 版本自动安装。
$wailsExe = $null
$wailsCmd = Get-Command wails3 -ErrorAction SilentlyContinue
if ($wailsCmd) {
    $wailsExe = $wailsCmd.Source
    Write-Host "wails3：$wailsExe"
} else {
    $wailsModuleVersion = "v3.0.0"
    $goModText = Get-Content -LiteralPath (Join-Path $RepoRoot "go.mod") -Raw
    if ($goModText -match "github\.com/wailsapp/wails/v3\s+(v\S+)") {
        $wailsModuleVersion = $Matches[1]
    }
    if ($NoToolBootstrap) {
        Fail "未找到 wails3 CLI。请执行「go install github.com/wailsapp/wails/v3/cmd/wails3@$wailsModuleVersion」后重试（或去掉 -NoToolBootstrap 让脚本自动安装）。"
    }
    Write-Step "安装 wails3 CLI（go install github.com/wailsapp/wails/v3/cmd/wails3@$wailsModuleVersion）"
    & go install "github.com/wailsapp/wails/v3/cmd/wails3@$wailsModuleVersion"
    if ($LASTEXITCODE -ne 0) {
        Fail "go install wails3 失败（退出码 $LASTEXITCODE）。请检查网络后重试。"
    }
    $goBin = (& go env GOBIN)
    if (-not $goBin) {
        $goBin = Join-Path (& go env GOPATH) "bin"
    }
    $wailsExe = Join-Path $goBin "wails3.exe"
    if (-not (Test-Path -LiteralPath $wailsExe)) {
        Fail "wails3 安装后未找到 $wailsExe。请把 GOPATH/bin 加入 PATH 后重试。"
    }
    # 让 Taskfile 里以 wails3 名字递归调用的任务也能找到它。
    $env:PATH = "$goBin;$env:PATH"
    Write-Host "wails3：$wailsExe（已自动安装）"
}

$webView2Version = Get-WebView2Version
if ($webView2Version) {
    Write-Host "WebView2 运行时：$webView2Version"
} else {
    Write-Warn "未检测到 WebView2 运行时。构建不受影响，但在本机运行产物前需安装：winget install --id Microsoft.EdgeWebView2Runtime（详见 docs/deployment-windows.md）。"
}

# ---------------------------------------------------------------------------
Write-Step "构建 Windows 可执行文件（wails3 task build）"
$taskArgs = @("task", "build")
# 版本号：优先环境变量 VERSION，其次 git describe，失败回退 dev。
# 必须通过环境变量传给 wails3 task build；命令行参数形式 VERSION=... 不生效。
$version = $env:VERSION
if (-not $version) {
    $version = "dev"
    if (Get-Command git -ErrorAction SilentlyContinue) {
        $described = (& git describe --tags --always --dirty 2>$null)
        if ($LASTEXITCODE -eq 0 -and $described) {
            $version = ($described | Select-Object -First 1)
        }
    }
}
$env:VERSION = $version
if ($Dev) {
    $taskArgs += "DEV=true"
}
if ($Output) {
    $outputVar = $Output
    if ($outputVar -match "(?i)\.exe$") {
        $outputVar = $outputVar -replace "(?i)\.exe$", ""
    }
    $taskArgs += "OUTPUT=$outputVar"
}
$buildExit = 0
Push-Location $RepoRoot
try {
    & $wailsExe @taskArgs
    $buildExit = $LASTEXITCODE
} finally {
    Pop-Location
}
if ($buildExit -ne 0) {
    Fail "构建失败（wails3 task build 退出码 $buildExit）。请按上方输出排查；首次构建需联网拉取 Go/npm 依赖。"
}

$outputVar = $Output
if (-not $outputVar) {
    $outputVar = Join-Path "bin" "zhan-tie-dan"
}
if ($outputVar -match "(?i)\.exe$") {
    $outputVar = $outputVar -replace "(?i)\.exe$", ""
}
$exePath = $outputVar
if (-not [System.IO.Path]::IsPathRooted($exePath)) {
    $exePath = Join-Path $RepoRoot $exePath
}
$exePath = "$exePath.exe"
if (-not (Test-Path -LiteralPath $exePath)) {
    Fail "构建命令已结束但未找到产物：$exePath。请确认 OUTPUT 变量与 build/windows/Taskfile.yml 一致。"
}

$exeFile = Get-Item -LiteralPath $exePath
$exeHash = Get-FileHash -LiteralPath $exePath -Algorithm SHA256

# ---------------------------------------------------------------------------
if ($SmokeTest) {
    Write-Step "冒烟测试：以 -headless 启动产物并请求手机入口"
    $port = Get-Random -Minimum 20000 -Maximum 40000
    $dataDir = Join-Path ([System.IO.Path]::GetTempPath()) ("ztd-smoke-" + [guid]::NewGuid().ToString("N"))
    $oldDataDir = $env:ZTD_DATA_DIR
    $oldPort = $env:ZTD_HTTP_PORT
    $env:ZTD_DATA_DIR = $dataDir
    $env:ZTD_HTTP_PORT = [string]$port
    $smokeFailure = $null
    $proc = Start-Process -FilePath $exePath -ArgumentList "-headless" -PassThru -WindowStyle Hidden
    try {
        $url = "http://127.0.0.1:$port/m/"
        $deadline = (Get-Date).AddSeconds(15)
        $ok = $false
        while ((Get-Date) -lt $deadline) {
            if ($proc.HasExited) {
                break
            }
            try {
                $resp = Invoke-WebRequest -UseBasicParsing -ErrorAction Stop -Uri $url -TimeoutSec 2
                if ($resp.StatusCode -eq 200) {
                    $ok = $true
                    break
                }
            } catch {
                Start-Sleep -Milliseconds 300
            }
        }
        if ($ok) {
            Write-Host "冒烟测试通过：$url 返回 200" -ForegroundColor Green
        } elseif ($proc.HasExited) {
            $smokeFailure = "产物启动后立即退出（退出码 $($proc.ExitCode)）。请在本机直接运行 exe 查看报错（可在命令行加 -headless 并重定向日志 2> ztd.log）。"
        } else {
            $smokeFailure = "冒烟测试失败：15 秒内未能访问 $url。请检查端口占用与数据库初始化日志。"
        }
    } finally {
        if (-not $proc.HasExited) {
            Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
        }
        Start-Sleep -Milliseconds 300
        Remove-Item -LiteralPath $dataDir -Recurse -Force -ErrorAction SilentlyContinue
        $env:ZTD_DATA_DIR = $oldDataDir
        $env:ZTD_HTTP_PORT = $oldPort
    }
    if ($smokeFailure) {
        Fail $smokeFailure
    }
}

# ---------------------------------------------------------------------------
Write-Step "构建完成"
Write-Host "产物：$exePath"
Write-Host ("大小：{0:N1} MB" -f ($exeFile.Length / 1MB))
Write-Host "SHA256：$($exeHash.Hash)"
Write-Host ""
Write-Host "后续步骤："
Write-Host "  1. 把 exe 复制到目标电脑运行（首次运行自动创建数据目录 %LOCALAPPDATA%\ZhanTieDan）。"
Write-Host "  2. WebView2 运行时、防火墙、数据备份、开机自启等部署说明见 docs/deployment-windows.md。"
Write-Host "  3. 真机打印打样与手机扫码验收见 docs/acceptance-checklist.md。"
