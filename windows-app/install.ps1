param(
    [string]$InstallDir = "$env:LOCALAPPDATA\Programs\ChromiumGo",
    [switch]$DesktopShortcut
)
$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Push-Location $Root
try {
    # 1. Stop any running installed instance so executables can be replaced cleanly.
    Get-Process ChromiumGoUI, chromiumgo-engine -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 250

    # 2. Build fresh engine + WPF XAML host (with embedded icon).
    $OutDir = "bin\windows-amd64"
    & "$Root\windows-app\build.ps1" -OutDir $OutDir

    # 3. Copy binaries and icon to %LOCALAPPDATA%\Programs\ChromiumGo.
    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    Copy-Item -Force "$Root\$OutDir\chromiumgo-engine.exe" "$InstallDir\chromiumgo-engine.exe"
    Copy-Item -Force "$Root\$OutDir\ChromiumGoUI.exe" "$InstallDir\ChromiumGoUI.exe"
    if (Test-Path "$Root\$OutDir\ChromiumGo.ico") {
        Copy-Item -Force "$Root\$OutDir\ChromiumGo.ico" "$InstallDir\ChromiumGo.ico"
    }

    # 4. Register Start Menu shortcut so "ChromiumGo" appears in Windows 11 Search / Start Menu.
    $startMenuDir = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs"
    $shortcutPath = Join-Path $startMenuDir "ChromiumGo.lnk"
    $wshell = New-Object -ComObject WScript.Shell
    $sc = $wshell.CreateShortcut($shortcutPath)
    $sc.TargetPath = "$InstallDir\ChromiumGoUI.exe"
    $sc.WorkingDirectory = $InstallDir
    $sc.Description = "ChromiumGo Pure-Go Browser (Windows 11 XAML + Protobuf)"
    if (Test-Path "$InstallDir\ChromiumGo.ico") {
        $sc.IconLocation = "$InstallDir\ChromiumGo.ico,0"
    } else {
        $sc.IconLocation = "$InstallDir\ChromiumGoUI.exe,0"
    }
    $sc.Save()

    if ($DesktopShortcut) {
        $desktopPath = Join-Path ([Environment]::GetFolderPath("Desktop")) "ChromiumGo.lnk"
        $dsc = $wshell.CreateShortcut($desktopPath)
        $dsc.TargetPath = "$InstallDir\ChromiumGoUI.exe"
        $dsc.WorkingDirectory = $InstallDir
        $dsc.Description = "ChromiumGo Pure-Go Browser"
        $dsc.IconLocation = $sc.IconLocation
        $dsc.Save()
    }

    # 5. Notify Windows Explorer shell to refresh cached Start Menu / shortcut icons immediately.
    try {
        Add-Type -Namespace Win32 -Name ShellNotify -MemberDefinition @"
[System.Runtime.InteropServices.DllImport("shell32.dll")]
public static extern void SHChangeNotify(int eventId, int flags, System.IntPtr item1, System.IntPtr item2);
"@
        [Win32.ShellNotify]::SHChangeNotify(0x08000000, 0x0000, [IntPtr]::Zero, [IntPtr]::Zero)
    } catch {}

    Write-Host "Installed ChromiumGo to: $InstallDir"
    Write-Host "Start Menu shortcut:     $shortcutPath"
    Write-Host "You can now launch 'ChromiumGo' from Windows 11 Start Menu / Search."
} finally {
    Pop-Location
}
