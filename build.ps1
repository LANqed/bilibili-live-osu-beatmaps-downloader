$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
$WebDir = Join-Path $Root "web"
$DistDir = Join-Path $Root "dist"

New-Item -ItemType Directory -Force -Path $DistDir | Out-Null

Write-Host "[1/2] Building Material Design 2 Web UI..."
Push-Location $WebDir
try {
    if (-not (Get-Command bun -ErrorAction SilentlyContinue)) {
        $env:PATH = "$env:LOCALAPPDATA\Microsoft\WinGet\Links;$env:USERPROFILE\.bun\bin;$env:PATH"
    }
    bun run build
} finally {
    Pop-Location
}

Write-Host "[2/2] Compiling bilibili-osu-downloader.exe..."
Push-Location $Root
try {
    $env:CGO_ENABLED = "0"
    $Commit = ""
    $Version = "dev"
    if (Get-Command git -ErrorAction SilentlyContinue) {
        $prevEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $Commit = (git rev-parse HEAD 2>$null | Out-String).Trim()
            $ExactTag = (git tag --points-at HEAD 2>$null | Select-Object -First 1 | Out-String).Trim()
        } finally {
            $ErrorActionPreference = $prevEAP
        }
        if ($ExactTag) {
            $Version = $ExactTag
        } elseif ($Commit) {
            $Version = "dev-" + $Commit.Substring(0, [Math]::Min(7, $Commit.Length))
        }
    }
    $LdFlags = "-s -w -X bilibili-osu-downloader/internal/version.Version=$Version -X bilibili-osu-downloader/internal/version.Commit=$Commit"
    go build -trimpath -ldflags $LdFlags -o (Join-Path $DistDir "bilibili-osu-downloader.exe") ./cmd/bilibili-osu-downloader
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
} finally {
    Pop-Location
}

Write-Host "Build complete ($Version):"
Write-Host "  - $(Join-Path $DistDir 'bilibili-osu-downloader.exe')"
