param(
    [string]$OutDir = "bin\windows-amd64"
)
$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Push-Location $Root
try {
    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

    Write-Host "Building pure-Go chromiumgo-engine.exe (CGO_ENABLED=0)..."
    $env:CGO_ENABLED = "0"
    go build -trimpath -o "$OutDir\chromiumgo-engine.exe" ./cmd/chromiumgo-engine
    if ($LASTEXITCODE -ne 0) { throw "go build chromiumgo-engine failed" }

    # Generate a crisp multi-size 32-bit PNG-encoded ChromiumGo.ico (16, 32, 48, 64, 256 px)
    # from assets/logo.png. (System.Drawing.Icon.Save() degrades alpha/colors, so we write
    # a standard Vista/Win11 PNG-in-ICO container directly.)
    $logoPng = Join-Path $Root "assets\logo.png"
    $icoPath = Join-Path $Root "$OutDir\ChromiumGo.ico"
    $iconArgs = @()
    if (Test-Path $logoPng) {
        try {
            Add-Type -AssemblyName System.Drawing
            $src = New-Object System.Drawing.Bitmap($logoPng)
            $sizes = @(16, 32, 48, 64, 256)
            $pngBlobs = New-Object System.Collections.ArrayList
            foreach ($sz in $sizes) {
                $dst = New-Object System.Drawing.Bitmap($sz, $sz, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
                $g = [System.Drawing.Graphics]::FromImage($dst)
                $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
                $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
                $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
                $g.Clear([System.Drawing.Color]::Transparent)
                $g.DrawImage($src, 0, 0, $sz, $sz)
                $g.Dispose()
                $ms = New-Object System.IO.MemoryStream
                $dst.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
                [void]$pngBlobs.Add($ms.ToArray())
                $ms.Dispose()
                $dst.Dispose()
            }
            $src.Dispose()

            $icoStream = New-Object System.IO.FileStream($icoPath, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write)
            $bw = New-Object System.IO.BinaryWriter($icoStream)
            # ICONDIR header: reserved(0), type(1=ICO), count
            $bw.Write([uint16]0)
            $bw.Write([uint16]1)
            $bw.Write([uint16]$sizes.Count)

            $offset = 6 + (16 * $sizes.Count)
            for ($i = 0; $i -lt $sizes.Count; $i++) {
                $sz = $sizes[$i]
                $blob = [byte[]]$pngBlobs[$i]
                $dim = if ($sz -ge 256) { [byte]0 } else { [byte]$sz }
                $bw.Write($dim)              # width (0 = 256)
                $bw.Write($dim)              # height (0 = 256)
                $bw.Write([byte]0)           # color palette
                $bw.Write([byte]0)           # reserved
                $bw.Write([uint16]1)         # color planes
                $bw.Write([uint16]32)        # bits per pixel
                $bw.Write([uint32]$blob.Length)
                $bw.Write([uint32]$offset)
                $offset += $blob.Length
            }
            for ($i = 0; $i -lt $sizes.Count; $i++) {
                $bw.Write([byte[]]$pngBlobs[$i])
            }
            $bw.Flush()
            $bw.Close()
            $icoStream.Close()
            $iconArgs = @("/win32icon:$icoPath")
        } catch {
            Write-Warning "Could not generate ChromiumGo.ico: $_"
        }
    }

    $csc = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
    if (-not (Test-Path $csc)) {
        throw "Built-in C# compiler not found at $csc"
    }
    $wpfDir = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\WPF"

    Write-Host "Building thin Windows 11 WPF XAML host (ChromiumGoUI.exe)..."
    & $csc /nologo /target:winexe /optimize+ `
        @iconArgs `
        /out:"$OutDir\ChromiumGoUI.exe" `
        /reference:"$wpfDir\PresentationFramework.dll" `
        /reference:"$wpfDir\PresentationCore.dll" `
        /reference:"$wpfDir\WindowsBase.dll" `
        /reference:System.Xaml.dll `
        windows-app\Program.cs
    if ($LASTEXITCODE -ne 0) { throw "csc build ChromiumGoUI.exe failed" }

    Write-Host "Built: $OutDir\chromiumgo-engine.exe and $OutDir\ChromiumGoUI.exe"
} finally {
    Pop-Location
}
