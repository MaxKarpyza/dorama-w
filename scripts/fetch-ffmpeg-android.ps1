<#
.SYNOPSIS
  Скачивает готовые бинари FFmpeg/FFprobe для Android (arm64-v8a, x86_64) и раскладывает их в build\android\ffmpeg\<abi>.

.DESCRIPTION
  Источник: релизы tqk2811/FFmpegBuild (Release-2026-08-10), сборки LGPL/shared/full для Android.
  Из архивов берутся bin/ffmpeg, bin/ffprobe и все lib/*.so (включая libc++_shared.so) и кладутся
  в build\android\ffmpeg\<abi> под именами libffmpeg.so, libffprobe.so и исходными именами .so.
  Скрипт идемпотентен: при наличии всех файлов повторное скачивание пропускается (ключ -Force).
#>
[CmdletBinding()]
param(
    [switch]$Force
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$root = Split-Path $PSScriptRoot -Parent
$out = Join-Path $root "build/android/ffmpeg"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) "doramaw-ffmpeg"

$release = 'Release-2026-08-10'
$baseUrl = "https://github.com/tqk2811/FFmpegBuild/releases/download/$release"

$targets = @(
    [pscustomobject]@{ Abi = 'arm64-v8a'; File = 'ffmpeg-n9.0-2-g03d9533176-android-arm64-v8a-lgpl-shared-full.tar.xz' }
    [pscustomobject]@{ Abi = 'x86_64';   File = 'ffmpeg-n9.0-2-g03d9533176-android-x86_64-lgpl-shared-full.tar.xz' }
)

$required = @(
    'libffmpeg.so', 'libffprobe.so', 'libavcodec.so', 'libavdevice.so', 'libavfilter.so',
    'libavformat.so', 'libavutil.so', 'libswresample.so', 'libswscale.so', 'libc++_shared.so'
)

function Test-Complete {
    param([string]$Abi)
    $dir = Join-Path $out $Abi
    foreach ($f in $required) {
        if (-not (Test-Path (Join-Path $dir $f))) { return $false }
    }
    return $true
}

function Get-Archive {
    param([string]$Url, [string]$Dest)
    Write-Host "  скачивание: $Url" -ForegroundColor Cyan
    try {
        Invoke-WebRequest -Uri $Url -OutFile $Dest -UseBasicParsing -MaximumRedirection 10 -TimeoutSec 900
    } catch {
        Write-Warning "Invoke-WebRequest не сработал ($($_.Exception.Message)), пробуем curl"
        $curl = if ($IsWindows) { "curl.exe" } else { "curl" }
        & $curl -L --fail --retry 3 --retry-delay 5 -o $Dest $Url
        if ($LASTEXITCODE -ne 0) { throw "Не удалось скачать $Url (curl exit $LASTEXITCODE)" }
    }
    if (-not (Test-Path $Dest)) { throw "Файл не создан: $Dest" }
    Write-Host ("  размер: {0:N1} МБ" -f ((Get-Item $Dest).Length / 1MB)) -ForegroundColor DarkGray
}

function Expand-ArchiveXz {
    param([string]$Archive, [string]$DestDir)
    New-Item -ItemType Directory -Force -Path $DestDir | Out-Null
    $tar = if ($IsWindows) { "tar.exe" } else { "tar" }
    & $tar -xf $Archive -C $DestDir
    if ($LASTEXITCODE -ne 0) { throw "tar не смог распаковать $Archive (exit $LASTEXITCODE)" }
}

function Find-File {
    param([string]$Root, [string]$Name)
    Get-ChildItem -Path $Root -Recurse -File -Filter $Name -ErrorAction SilentlyContinue |
        Select-Object -First 1
}

Write-Host "=== FFmpeg для Android ===" -ForegroundColor Green
Write-Host "out: $out"

$needDownload = $Force
if (-not $needDownload) {
    foreach ($t in $targets) {
        if (-not (Test-Complete $t.Abi)) { $needDownload = $true }
    }
}

if (-not $needDownload) {
    Write-Host "Все файлы уже на месте — скачивание пропущено (используйте -Force для обновления)." -ForegroundColor Yellow
} else {
    if ($Force) { Write-Host "Режим -Force: перезакачиваем." -ForegroundColor Yellow }
    if (Test-Path $tmp) { Remove-Item $tmp -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $tmp | Out-Null

    foreach ($t in $targets) {
        Write-Host "ABI: $($t.Abi)" -ForegroundColor Cyan
        $archive = Join-Path $tmp $t.File
        Get-Archive -Url "$baseUrl/$($t.File)" -Dest $archive

        $extract = Join-Path $tmp $t.Abi
        Expand-ArchiveXz -Archive $archive -DestDir $extract

        $binFfmpeg = Find-File -Root $extract -Name 'ffmpeg'
        $binFfprobe = Find-File -Root $extract -Name 'ffprobe'
        if (-not $binFfmpeg) { throw "Не найден bin/ffmpeg в архиве $($t.File)" }
        if (-not $binFfprobe) { throw "Не найден bin/ffprobe в архиве $($t.File)" }

        $binDir = Split-Path $binFfmpeg.FullName -Parent
        $pkgRoot = Split-Path $binDir -Parent
        $libDir = Join-Path $pkgRoot 'lib'
        if (-not (Test-Path $libDir)) {
            $found = Find-File -Root $extract -Name 'libavcodec.so'
            if ($found) { $libDir = Split-Path $found.FullName -Parent }
        }
        if (-not (Test-Path $libDir)) { throw "Не найден каталог lib/ в архиве $($t.File)" }
        Write-Host "  bin: $binDir" -ForegroundColor DarkGray
        Write-Host "  lib: $libDir" -ForegroundColor DarkGray

        $dst = Join-Path $out $t.Abi
        New-Item -ItemType Directory -Force -Path $dst | Out-Null

        Copy-Item $binFfmpeg.FullName (Join-Path $dst 'libffmpeg.so') -Force
        Copy-Item $binFfprobe.FullName (Join-Path $dst 'libffprobe.so') -Force
        Get-ChildItem $libDir -File -Filter '*.so' | ForEach-Object {
            Copy-Item $_.FullName (Join-Path $dst $_.Name) -Force
        }

        $missing = $required | Where-Object { -not (Test-Path (Join-Path $dst $_)) }
        if ($missing) { throw "ABI $($t.Abi): отсутствуют файлы: $($missing -join ', ')" }
        Write-Host "  готово: $dst" -ForegroundColor Green
    }
}

Write-Host ""
Write-Host "=== Итог ===" -ForegroundColor Green
$rows = foreach ($t in $targets) {
    $dst = Join-Path $out $t.Abi
    foreach ($f in $required) {
        $p = Join-Path $dst $f
        if (Test-Path $p) {
            $len = (Get-Item $p).Length
            [pscustomobject]@{ Abi = $t.Abi; File = $f; Size = ("{0:N2} МБ" -f ($len / 1MB)); Bytes = $len; Path = $p }
        }
    }
}
$rows | Sort-Object Abi, File | ForEach-Object {
    '{0,-10} {1,-24} {2,12}  {3}' -f $_.Abi, $_.File, $_.Size, $_.Path
}
$total = ($rows | Measure-Object -Property Bytes -Sum).Sum
Write-Host ""
Write-Host ("Всего файлов: {0}, суммарный размер: {1:N1} МБ" -f $rows.Count, ($total / 1MB)) -ForegroundColor Green
