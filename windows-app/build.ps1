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

    # Generate ChromiumGo.ico from assets/logo.png if present (using built-in .NET System.Drawing).
    $logoPng = Join-Path $Root "assets\logo.png"
    $icoPath = Join-Path $Root "$OutDir\ChromiumGo.ico"
    $iconArgs = @()
    if (Test-Path $logoPng) {
        try {
            Add-Type -AssemblyName System.Drawing
            $bmp = New-Object System.Drawing.Bitmap($logoPng)
            $resized = New-Object System.Drawing.Bitmap($bmp, (New-Object System.Drawing.Size(64, 64)))
            $hIcon = $resized.GetHicon()
            $ico = [System.Drawing.Icon]::FromHandle($hIcon)
            $fs = [System.IO.File]::Open($icoPath, [System.IO.FileMode]::Create)
            $ico.Save($fs)
            $fs.Close()
            $ico.Dispose()
            $resized.Dispose()
            $bmp.Dispose()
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
