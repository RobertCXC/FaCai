[CmdletBinding()]
param(
    [switch]$SkipTest,
    [switch]$SkipServer,
    [switch]$SkipDesktop,
    [switch]$Clean
)

$ErrorActionPreference = "Stop"

$RepoRoot = $PSScriptRoot
$SrcDir = Join-Path $RepoRoot "src"
$FrontendDir = Join-Path $SrcDir "frontend"
$FrontendDistDir = Join-Path $FrontendDir "dist"
$OutDir = Join-Path $RepoRoot "output"
$DesktopDir = Join-Path $SrcDir "cmd\desktop"
$DesktopRawExe = Join-Path $DesktopDir "build\bin\GiveMeMoney.exe"
$DesktopExe = Join-Path $OutDir "GiveMeMoney.exe"
$ServerExe = Join-Path $OutDir "server.exe"

function Assert-Tool {
    param([string]$Name, [string]$Hint)
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "Required tool '$Name' not found in PATH. $Hint"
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
        Write-Host "`n==> [3/4] Building Wails desktop app..." -ForegroundColor Cyan
        Push-Location $DesktopDir
        try {
            $wailsArgs = @("build", "-s")
            if ($Clean) {
                $wailsArgs += "-clean"
            }
            & wails @wailsArgs
            if ($LASTEXITCODE -ne 0) {
                throw "wails build failed with exit code $LASTEXITCODE"
            }
            if (-not (Test-Path $OutDir)) {
                New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
            }
            Copy-Item -Path $DesktopRawExe -Destination $DesktopExe -Force
        } finally {
            Pop-Location
        }
    } else {
        Write-Host "`n==> [3/4] Skipping Wails desktop build (-SkipDesktop)." -ForegroundColor Yellow
    }

    if (-not $SkipServer) {
        Write-Host "`n==> [4/4] Building Web server binary (CGO_ENABLED=0)..." -ForegroundColor Cyan
        if (-not (Test-Path $OutDir)) {
            New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
        }
        Push-Location $SrcDir
        try {
            go build -o $ServerExe ./cmd/server
            if ($LASTEXITCODE -ne 0) {
                throw "go build ./cmd/server failed with exit code $LASTEXITCODE"
            }
        } finally {
            Pop-Location
        }
    } else {
        Write-Host "`n==> [3/3] Skipping Web server build (-SkipServer)." -ForegroundColor Yellow
    }

    $sw.Stop()
    Write-Host "`nBuild succeeded in $([math]::Round($sw.Elapsed.TotalSeconds, 1))s." -ForegroundColor Green
    if (-not $SkipDesktop -and (Test-Path $DesktopExe)) {
        Write-Host "  Desktop: $DesktopExe" -ForegroundColor Green
    }
    if (-not $SkipServer -and (Test-Path $ServerExe)) {
        Write-Host "  Server : $ServerExe" -ForegroundColor Green
    }
} finally {
    if ($null -eq $prevCgo) {
        Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    } else {
        $env:CGO_ENABLED = $prevCgo
    }
}
