# Генерация растровых иконок приложения для Android из build\appicon.png.
#
#   pwsh -File scripts/make-icons.ps1
#
# Записывает ic_launcher.png и ic_launcher_round.png (с круглым клипом)
# в build\android\app\src\main\res\mipmap-<density>\.
# Адаптивные слои (drawable/ic_launcher_*.xml) — векторные и здесь не создаются.

Add-Type -AssemblyName System.Drawing

$root = Split-Path $PSScriptRoot -Parent
$src = Join-Path $root "build\appicon.png"
if (-not (Test-Path $src)) { throw "Нет исходника иконки: $src" }

$img = [System.Drawing.Image]::FromFile($src)

function Save-Scaled([string]$path, [int]$size, [switch]$Round) {
    $bmp = New-Object System.Drawing.Bitmap($size, $size)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.Clear([System.Drawing.Color]::Transparent)

    if ($Round) {
        $clip = New-Object System.Drawing.Drawing2D.GraphicsPath
        $clip.AddEllipse(0, 0, $size, $size)
        $g.SetClip($clip)
    }
    $g.DrawImage($img, 0, 0, $size, $size)
    $g.Dispose()

    $dir = Split-Path $path -Parent
    New-Item -ItemType Directory -Force $dir | Out-Null
    $bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
}

$sizes = @{ mdpi = 48; hdpi = 72; xhdpi = 96; xxhdpi = 144; xxxhdpi = 192 }
foreach ($kv in $sizes.GetEnumerator()) {
    $dir = Join-Path $root "build\android\app\src\main\res\mipmap-$($kv.Key)"
    Save-Scaled (Join-Path $dir "ic_launcher.png") $kv.Value
    Save-Scaled (Join-Path $dir "ic_launcher_round.png") $kv.Value -Round
}

$img.Dispose()

Get-ChildItem (Join-Path $root "build\android\app\src\main\res") -Recurse -Filter 'ic_launcher*.png' |
    Select-Object Name, Length
