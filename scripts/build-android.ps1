# Сборка Android-версии DoramaW (Windows, Linux, macOS).
#
# Wails-шаблон собирает Android через POSIX-скрипты (uname/sh/gradlew), на Windows
# они не работают, поэтому шаги повторены здесь на PowerShell:
#   1) overlay + биндинги, 2) фронтенд, 3) libwails.so через NDK, 4) Gradle, 5) adb.
#
# Результат всегда в bin/doramaw.apk — рядом с bin/doramaw.exe.
#
# Использование:
#   pwsh -File scripts/build-android.ps1                 # debug APK (обе архитектуры)
#   pwsh -File scripts/build-android.ps1 -Arch arm64     # только arm64 (устройство)
#   pwsh -File scripts/build-android.ps1 -Arch amd64     # только x86_64 (эмулятор)
#   pwsh -File scripts/build-android.ps1 -Install        # собрать и установить
#   pwsh -File scripts/build-android.ps1 -SkipFrontend   # не пересобирать фронтенд

param(
    [ValidateSet("amd64", "arm64", "all")]
    [string]$Arch = "all",
    [switch]$Install,
    [switch]$SkipFrontend
)

$ErrorActionPreference = "Stop"
$root = Split-Path $PSScriptRoot -Parent
$sdk = $env:ANDROID_HOME
if (-not $sdk) {
    if ($IsWindows) { $sdk = "C:\Android\sdk" } else { throw "Android SDK не найден: задайте ANDROID_HOME" }
}
$ndk = $env:ANDROID_NDK_HOME
if (-not $ndk) {
    $ndk = Get-ChildItem (Join-Path $sdk "ndk/*") -Directory | Sort-Object Name | Select-Object -Last 1 -ExpandProperty FullName
}
if (-not $ndk) { throw "Android NDK не найден: задайте ANDROID_NDK_HOME" }

$prebuilt = Get-ChildItem (Join-Path $ndk "toolchains/llvm/prebuilt/*") -Directory | Select-Object -First 1 -ExpandProperty FullName
if (-not $prebuilt) { throw "Не найден toolchain в NDK: $ndk" }
$toolchain = Join-Path $prebuilt "bin"
$clangSuffix = if ($IsWindows) { ".cmd" } else { "" }

# GOARCH -> (каталог jniLibs, цель clang, доп. флаги линковки)
$targets = @{
    "amd64" = @{ Abi = "x86_64";   Target = "x86_64-linux-android24";  Ldflags = $null }
    "arm64" = @{ Abi = "arm64-v8a"; Target = "aarch64-linux-android24"; Ldflags = "-extldflags=-Wl,-z,max-page-size=16384" }
}
if ($Arch -eq "all") { $builds = @("amd64", "arm64") } else { $builds = @($Arch) }

# Переменные окружения восстанавливаем в finally — вызов идёт из шелла,
# иначе последующие go-сборки соберутся под android.
$saved = @{}
foreach ($name in @("CC", "CXX", "GOOS", "GOARCH", "CGO_ENABLED")) {
    $saved[$name] = [Environment]::GetEnvironmentVariable($name, "Process")
}

$env:ANDROID_HOME = $sdk
if (-not $env:JAVA_HOME) {
    $java = (Get-Command java -ErrorAction SilentlyContinue).Source
    if ($java) { $env:JAVA_HOME = Split-Path (Split-Path $java -Parent) -Parent }
}

Push-Location $root
try {
    Write-Host "1/6 overlay для android"
    & wails3 android overlay:gen -out build/android/overlay.json -config build/config.yml
    if ($LASTEXITCODE -ne 0) { throw "overlay:gen" }

    Write-Host "2/6 биндинги"
    # Биндинги генерируем на хосте как есть: с GOOS=android + CGO_ENABLED=0
    # wails3 на Windows не резолвит пакеты (0 сервисов) и затирает bindings.
    & wails3 generate bindings -f '-tags=android' -clean=true -ts -i
    if ($LASTEXITCODE -ne 0) { throw "generate bindings" }

    if ($SkipFrontend) {
        Write-Host "3/6 фронтенд пропущен (-SkipFrontend)"
    } else {
        Write-Host "3/6 фронтенд"
        Push-Location frontend
        try {
            & pnpm build
            if ($LASTEXITCODE -ne 0) { throw "frontend build" }
        } finally {
            Pop-Location
        }
    }

    Write-Host "4/6 libwails.so"
    foreach ($arch in $builds) {
        $t = $targets[$arch]
        $env:CC = Join-Path $toolchain "$($t.Target)-clang$clangSuffix"
        $env:CXX = Join-Path $toolchain "$($t.Target)-clang++$clangSuffix"
        $env:CGO_ENABLED = "1"
        $env:GOOS = "android"
        $env:GOARCH = $arch

        $jni = "build/android/app/src/main/jniLibs/$($t.Abi)"
        New-Item -ItemType Directory -Force $jni | Out-Null
        Write-Host "  $arch -> $($t.Abi)"
        if ($t.Ldflags) {
            # 16 КБ-выравнивание страниц для Android 15+.
            & go build -buildmode=c-shared -overlay build/android/overlay.json `
                -tags android,debug -buildvcs=false -gcflags=all=-l `
                -ldflags $t.Ldflags `
                -o "$jni/libwails.so" .
        } else {
            & go build -buildmode=c-shared -overlay build/android/overlay.json `
                -tags android,debug -buildvcs=false -gcflags=all=-l `
                -o "$jni/libwails.so" .
        }
        if ($LASTEXITCODE -ne 0) { throw "go build c-shared ($arch)" }
    }

    Write-Host "5/6 ffmpeg/ffprobe в jniLibs"
    foreach ($arch in $builds) {
        $t = $targets[$arch]
        $src = "build/android/ffmpeg/$($t.Abi)"
        $dst = "build/android/app/src/main/jniLibs/$($t.Abi)"
        if (-not (Test-Path $src)) {
            Write-Warning "нет $src — ffmpeg/ffprobe не попадут в APK (запустите scripts/fetch-ffmpeg-android.ps1)"
            continue
        }
        New-Item -ItemType Directory -Force $dst | Out-Null
        Get-ChildItem $src -Filter *.so -File | ForEach-Object {
            Copy-Item $_.FullName (Join-Path $dst $_.Name) -Force
        }
    }

    Write-Host "6/6 Gradle"
    Push-Location build/android
    try {
        if ($IsWindows) {
            & .\gradlew.bat assembleDebug --no-daemon
        } else {
            & bash ./gradlew assembleDebug --no-daemon
        }
        if ($LASTEXITCODE -ne 0) { throw "gradle assembleDebug" }
    } finally {
        Pop-Location
    }

    $apk = "build/android/app/build/outputs/apk/debug/app-debug.apk"
    Copy-Item $apk "bin/doramaw.apk" -Force
    Write-Host "APK: bin/doramaw.apk"

    if ($Install) {
        Write-Host "установка"
        $adb = Join-Path $sdk "platform-tools/adb"
        if ($IsWindows) { $adb = "$adb.exe" }
        & $adb install -r "bin/doramaw.apk"
        & $adb shell am start -n ru.doramaw.app/com.wails.app.MainActivity
    }
}
finally {
    Pop-Location
    foreach ($name in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $saved[$name], "Process")
    }
}
