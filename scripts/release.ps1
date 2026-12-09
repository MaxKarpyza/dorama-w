# Сборка и публикация релиза DoramaW одной командой.
#
# Собирает Windows (exe + NSIS), Linux (tar.gz, deb, rpm) и Android (APK),
# создаёт тег v<версия> и публикует GitHub Release со всеми файлами.
#
# Использование:
#   pwsh -File scripts/release.ps1                  # собрать всё и опубликовать
#   pwsh -File scripts/release.ps1 -Draft           # черновик релиза
#   pwsh -File scripts/release.ps1 -SkipAndroid     # без APK (быстрее)
#   pwsh -File scripts/release.ps1 -DryRun          # только показать шаги
#
# Версия берётся из main.go, отдельно поднимать её скрипт не умеет:
# сначала правка версии во всех файлах, затем этот скрипт.

param(
    [switch]$SkipWindows,
    [switch]$SkipLinux,
    [switch]$SkipAndroid,
    [switch]$SkipInstaller,
    [switch]$Draft,
    [switch]$NoPush,
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

function Invoke-Step {
    param([string]$Title, [scriptblock]$Body)
    Write-Host ""
    Write-Host "=== $Title ===" -ForegroundColor Green
    & $Body
}

function Invoke-Tool {
    param([string]$Command, [string[]]$Arguments = @())
    if ($DryRun) {
        Write-Host ("  [dry-run] {0} {1}" -f $Command, ($Arguments -join " ")) -ForegroundColor DarkGray
        return
    }
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Command $($Arguments -join ' ') завершился с кодом $LASTEXITCODE" }
}

$versionLine = Select-String -Path main.go -Pattern 'var version = "([^"]+)"'
if (-not $versionLine) { throw "Не найдена версия в main.go" }
$version = $versionLine.Matches[0].Groups[1].Value
$tag = "v$version"
Write-Host "Версия: $version ($tag)" -ForegroundColor Cyan

if (-not $DryRun) {
    if (git status --porcelain) {
        throw "Рабочая копия не чистая: закоммитьте изменения перед релизом (git status)."
    }
    if (git rev-parse -q --verify "refs/tags/$tag") {
        throw "Тег $tag уже существует: поднимите версию или удалите тег."
    }
}

$dist = Join-Path $root "dist"
if (Test-Path $dist) { Remove-Item $dist -Recurse -Force }
New-Item -ItemType Directory -Force $dist | Out-Null

$savedEnv = @{}
foreach ($name in @("GOOS", "GOARCH", "CGO_ENABLED", "VERSION")) {
    $savedEnv[$name] = [Environment]::GetEnvironmentVariable($name, "Process")
}

try {
    if (-not $SkipAndroid) {
        Invoke-Step "Android APK" {
            Invoke-Tool "pwsh" @("-File", "scripts/fetch-ffmpeg-android.ps1")
            Invoke-Tool "pwsh" @("-File", "scripts/build-android.ps1", "-Arch", "all")
            if (-not $DryRun) {
                Copy-Item "bin/doramaw.apk" (Join-Path $dist "doramaw-$version-android.apk") -Force
            }
        }
    }

    if (-not $SkipLinux) {
        Invoke-Step "Linux: бинарник, deb, rpm" {
            $env:GOOS = "linux"
            $env:GOARCH = "amd64"
            $env:CGO_ENABLED = "0"
            Invoke-Tool "go" @("build", "-tags", "production,purego", "-trimpath", "-ldflags=-w -s", "-o", "bin/doramaw", ".")
            $env:VERSION = $version
            Invoke-Tool "task" @("linux:generate:dotdesktop")
            Invoke-Tool "task" @("linux:generate:deb")
            Invoke-Tool "task" @("linux:generate:rpm")
            if (-not $DryRun) {
                Invoke-Tool "tar" @("-C", "bin", "-czf", (Join-Path $dist "doramaw-$version-linux-amd64.tar.gz"), "doramaw")
                Copy-Item "bin/doramaw.deb" (Join-Path $dist "doramaw-$version-linux-amd64.deb") -Force
                Copy-Item "bin/doramaw.rpm" (Join-Path $dist "doramaw-$version-linux-amd64.rpm") -Force
            }
            # Вернуть окружение хоста: иначе Windows-сборка ниже получит GOOS=linux
            # и соберёт Linux-бинарник без тега purego.
            $env:GOOS = $savedEnv["GOOS"]
            $env:GOARCH = $savedEnv["GOARCH"]
            $env:CGO_ENABLED = $savedEnv["CGO_ENABLED"]
            $env:VERSION = $savedEnv["VERSION"]
        }
    }

    if (-not $SkipWindows) {
        Invoke-Step "Windows: exe" {
            Invoke-Tool "task" @("build")
            if (-not $DryRun) {
                Copy-Item "bin/doramaw.exe" (Join-Path $dist "doramaw-$version-windows-amd64.exe") -Force
                Compress-Archive (Join-Path $dist "doramaw-$version-windows-amd64.exe") `
                    (Join-Path $dist "doramaw-$version-windows-amd64-portable.zip") -Force
            }
        }
        if (-not $SkipInstaller) {
            Invoke-Step "Windows: установщик NSIS" {
                if (-not (Get-Command makensis -ErrorAction SilentlyContinue)) {
                    # NSIS часто установлен, но не прописан в PATH (особенно после choco).
                    $nsisDirs = @()
                    if ($env:ProgramFiles) { $nsisDirs += (Join-Path $env:ProgramFiles "NSIS") }
                    if (${env:ProgramFiles(x86)}) { $nsisDirs += (Join-Path ${env:ProgramFiles(x86)} "NSIS") }
                    if ($env:LOCALAPPDATA) { $nsisDirs += (Join-Path $env:LOCALAPPDATA "Programs\NSIS") }
                    foreach ($dir in $nsisDirs) {
                        if (Test-Path (Join-Path $dir "makensis.exe")) {
                            $env:PATH = "$dir;$env:PATH"
                            break
                        }
                    }
                }
                if (-not (Get-Command makensis -ErrorAction SilentlyContinue)) {
                    throw "makensis не найден. Установите NSIS (choco install nsis) или запустите с -SkipInstaller."
                }
                Invoke-Tool "task" @("package")
                if (-not $DryRun) {
                    Copy-Item "bin/doramaw-amd64-installer.exe" (Join-Path $dist "doramaw-$version-windows-amd64-installer.exe") -Force
                }
            }
        }
    }

    if ($DryRun) {
        Write-Host ""
        Write-Host "Dry-run: сборка пропущена, тег и релиз не создаются." -ForegroundColor Yellow
        return
    }

    Invoke-Step "Проверка артефактов" {
        $files = Get-ChildItem $dist -File
        if (-not $files) { throw "В dist нет файлов" }
        $files | Sort-Object Name | ForEach-Object { "  {0,-52} {1,8:N1} МБ" -f $_.Name, ($_.Length / 1MB) }
    }

    Invoke-Step "Тег и публикация" {
        if ($NoPush) {
            Write-Host "  -NoPush: тег и релиз не создаются" -ForegroundColor Yellow
        } else {
            Invoke-Tool "git" @("tag", $tag)
            Invoke-Tool "git" @("push", "origin", $tag)

            $notes = Join-Path ([System.IO.Path]::GetTempPath()) "doramaw-release-$version.md"
            $lines = Get-Content doc/changelog.md -Encoding UTF8
            $start = -1
            for ($i = 0; $i -lt $lines.Count; $i++) {
                if ($lines[$i] -match "^##\s+$([regex]::Escape($version))\b") { $start = $i; break }
            }
            if ($start -ge 0) {
                $section = @()
                for ($i = $start + 1; $i -lt $lines.Count; $i++) {
                    if ($lines[$i] -match '^##\s') { break }
                    $section += $lines[$i]
                }
                Set-Content -Path $notes -Value ($section -join "`n") -Encoding UTF8
            }

            $args = @("release", "create", $tag, "--title", "DoramaW $version")
            if (Test-Path $notes) { $args += @("--notes-file", $notes) } else { $args += "--generate-notes" }
            if ($Draft) { $args += "--draft" }
            $args += (Get-ChildItem $dist -File | ForEach-Object { $_.FullName })
            Invoke-Tool "gh" $args

            $url = gh release view $tag --json url --jq .url
            Write-Host "  Релиз: $url" -ForegroundColor Cyan
        }
    }
} finally {
    foreach ($name in $savedEnv.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnv[$name], "Process")
    }
}
