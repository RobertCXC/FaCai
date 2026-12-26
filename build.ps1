[CmdletBinding()]
param(
    [ValidateSet("Debug", "Release")]
    [string]$Mode = "Debug",
    [switch]$SkipTest,
    [switch]$SkipServer,
    [switch]$SkipDesktop,
    [switch]$Clean
)

$ErrorActionPreference = "Stop"

$IsRelease = ($Mode -eq "Release")
$NameSuffix = if ($IsRelease) { "-Release" } else { "" }
$LdFlags = if ($IsRelease) { "-s -w" } else { "" }

$RepoRoot = $PSScriptRoot
$SrcDir = Join-Path $RepoRoot "src"
$FrontendDir = Join-Path $SrcDir "frontend"
$OutDir = Join-Path $RepoRoot "output"
$DesktopDir = Join-Path $SrcDir "cmd\desktop"
$DesktopRawExe = Join-Path $DesktopDir "build\bin\GiveMeMoney.exe"

$DesktopExe = Join-Path $OutDir "GiveMeMoney$NameSuffix.exe"
$ServerExe = Join-Path $OutDir "server$NameSuffix.exe"
$ServerLinux = Join-Path $OutDir "server-linux$NameSuffix"

function Assert-Tool {
    param([string]$Name, [string]$Hint)
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "Required tool '$Name' not found in PATH. $Hint"
    }
}

function Clear-OutputDir {
    param([string]$Dir)
    if (-not (Test-Path $Dir)) {
        New-Item -ItemType Directory -Path $Dir -Force | Out-Null
        return
    }
    $dbExtensions = @("*.db", "*.db-wal", "*.db-shm", "*.db-journal", "*.sqlite", "*.sqlite3", "*.sqlite-wal", "*.sqlite-shm")
    Get-ChildItem -Path $Dir -Force | ForEach-Object {
        if ($_.PSIsContainer -and $_.Name -ieq "data") {
            return
        }
        $isDb = $false
        foreach ($pattern in $dbExtensions) {
            if ($_.Name -like $pattern) {
                $isDb = $true
                break
            }
        }
        if (-not $isDb) {
            try {
                Remove-Item -Path $_.FullName -Recurse -Force -ErrorAction Stop
            } catch {
                throw "无法清理 '$($_.FullName)'：文件可能正在运行中被占用，请先关闭相关程序后重试。"
            }
        }
    }
}

$sw = [System.Diagnostics.Stopwatch]::StartNew()
$prevCgo = $env:CGO_ENABLED
$env:CGO_ENABLED = "0"

try {
    Assert-Tool -Name "go" -Hint "Install Go 1.26+."
    Assert-Tool -Name "npm" -Hint "Install Node.js / npm."
    if (-not $SkipDesktop) {
        Assert-Tool -Name "wails" -Hint "Install Wails v2 CLI: go install github.com/wailsapp/wails/v2/cmd/wails@latest"
    }

    Write-Host "`n==> Mode: $Mode (Output: $OutDir)" -ForegroundColor Magenta
    Clear-OutputDir -Dir $OutDir

    Write-Host "`n==> [1/4] Building frontend (src/frontend/dist)..." -ForegroundColor Cyan
    Push-Location $FrontendDir
    try {
        npm run build
        if ($LASTEXITCODE -ne 0) {
            throw "npm run build failed with exit code $LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }

    if (-not $SkipTest) {
        Write-Host "`n==> [2/4] Running Go tests (CGO_ENABLED=0)..." -ForegroundColor Cyan
        Push-Location $SrcDir
        try {
            go test -count=1 ./...
            if ($LASTEXITCODE -ne 0) {
                throw "go test failed with exit code $LASTEXITCODE"
            }
        } finally {
            Pop-Location
        }
    } else {
        Write-Host "`n==> [2/4] Skipping Go tests (-SkipTest)." -ForegroundColor Yellow
    }

    if (-not $SkipDesktop) {
        Write-Host "`n==> [3/4] Building Wails desktop app ($Mode)..." -ForegroundColor Cyan
        Push-Location $DesktopDir
        try {
            $wailsArgs = @("build", "-s")
            if ($Clean) {
                $wailsArgs += "-clean"
            }
            if ($LdFlags) {
                $wailsArgs += @("-ldflags", $LdFlags)
            }
            & wails @wailsArgs
            if ($LASTEXITCODE -ne 0) {
                throw "wails build failed with exit code $LASTEXITCODE"
            }
            Copy-Item -Path $DesktopRawExe -Destination $DesktopExe -Force
        } finally {
            Pop-Location
        }
    } else {
        Write-Host "`n==> [3/4] Skipping Wails desktop build (-SkipDesktop)." -ForegroundColor Yellow
    }

    if (-not $SkipServer) {
        Write-Host "`n==> [4/4] Building Web server binaries ($Mode, CGO_ENABLED=0)..." -ForegroundColor Cyan
        Push-Location $SrcDir
        try {
            $winArgs = @("build")
            if ($LdFlags) {
                $winArgs += "-ldflags=$LdFlags"
            }
            $winArgs += @("-o", $ServerExe, "./cmd/server")
            & go @winArgs
            if ($LASTEXITCODE -ne 0) {
                throw "go build ./cmd/server (windows) failed with exit code $LASTEXITCODE"
            }

            $prevGoos = $env:GOOS
            $prevGoarch = $env:GOARCH
            try {
                $env:GOOS = "linux"
                $env:GOARCH = "amd64"
                $linArgs = @("build")
                if ($LdFlags) {
                    $linArgs += "-ldflags=$LdFlags"
                }
                $linArgs += @("-o", $ServerLinux, "./cmd/server")
                & go @linArgs
                if ($LASTEXITCODE -ne 0) {
                    throw "go build ./cmd/server (linux/amd64) failed with exit code $LASTEXITCODE"
                }
            } finally {
                if ($null -eq $prevGoos) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $prevGoos }
                if ($null -eq $prevGoarch) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $prevGoarch }
            }
        } finally {
            Pop-Location
        }
    } else {
        Write-Host "`n==> [4/4] Skipping Web server build (-SkipServer)." -ForegroundColor Yellow
    }

    $sw.Stop()
    Write-Host "`n$Mode build succeeded in $([math]::Round($sw.Elapsed.TotalSeconds, 1))s." -ForegroundColor Green
    if (-not $SkipDesktop -and (Test-Path $DesktopExe)) {
        Write-Host "  Desktop     : $DesktopExe" -ForegroundColor Green
    }
    if (-not $SkipServer -and (Test-Path $ServerExe)) {
        Write-Host "  Server (Win): $ServerExe" -ForegroundColor Green
    }
    if (-not $SkipServer -and (Test-Path $ServerLinux)) {
        Write-Host "  Server (Lin): $ServerLinux" -ForegroundColor Green
    }
} finally {
    if ($null -eq $prevCgo) {
        Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    } else {
        $env:CGO_ENABLED = $prevCgo
    }
}
