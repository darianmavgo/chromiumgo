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

    $csc = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
    if (-not (Test-Path $csc)) {
        throw "Built-in C# compiler not found at $csc"
    }
    $wpfDir = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\WPF"

    Write-Host "Building thin Windows 11 WPF XAML host (ChromiumGoUI.exe)..."
    & $csc /nologo /target:winexe /optimize+ `
        /out:"$OutDir\ChromiumGoUI.exe" `
        /reference:"$wpfDir\PresentationFramework.dll" `
        /reference:"$wpfDir\PresentationCore.dll" `
        /reference:"$wpfDir\WindowsBase.dll" `
        /reference:System.Xaml.dll `
        /reference:System.Web.Extensions.dll `
        windows-app\Program.cs
    if ($LASTEXITCODE -ne 0) { throw "csc build ChromiumGoUI.exe failed" }

    Write-Host "Built: $OutDir\chromiumgo-engine.exe and $OutDir\ChromiumGoUI.exe"
} finally {
    Pop-Location
}
