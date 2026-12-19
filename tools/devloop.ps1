param(
    [Parameter(Position = 0)]
    [string]$Command = "help",
    [Parameter(Position = 1, ValueFromRemainingArguments = $true)]
    [string[]]$Rest
)
$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Push-Location $Root
try {
    $OutDir = "bin\windows-amd64"
    $EngineBin = "$OutDir\chromiumgo-engine.exe"
    $UIBin = "$OutDir\ChromiumGoUI.exe"
    $UictlBin = "$OutDir\chromiumgo-uictl.exe"

    switch ($Command.ToLowerInvariant()) {
        "build" {
            & "$Root\windows-app\build.ps1" -OutDir $OutDir
        }
        "stop" {
            Get-Process ChromiumGoUI, chromiumgo-engine -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
        }
        "run" {
            & "$Root\windows-app\build.ps1" -OutDir $OutDir
            Write-Host "Launching ChromiumGoUI.exe on Windows 11..."
            if ($Rest -and $Rest.Count -gt 0) {
                Start-Process -FilePath "$Root\$UIBin" -ArgumentList $Rest
            } else {
                Start-Process -FilePath "$Root\$UIBin"
            }
        }
        "install" {
            if ($Rest -and $Rest.Count -gt 0) {
                & "$Root\windows-app\install.ps1" @Rest
            } else {
                & "$Root\windows-app\install.ps1"
            }
        }
        "watch" {
            $air = Get-Command air -ErrorAction SilentlyContinue
            $airBin = if ($air) { $air.Source } else { Join-Path (go env GOPATH) "bin\air.exe" }
            if (-not (Test-Path $airBin)) {
                Write-Host "Installing air (github.com/air-verse/air@latest)..."
                go install github.com/air-verse/air@latest
                if ($LASTEXITCODE -ne 0) { throw "go install air failed" }
            }
            Write-Host "Starting air hot-reload loop (.air.win11.toml)..."
            if ($Rest -and $Rest.Count -gt 0) {
                & $airBin -c "$Root\.air.win11.toml" @Rest
            } else {
                & $airBin -c "$Root\.air.win11.toml"
            }
        }
        "smoke" {
            & "$Root\windows-app\build.ps1" -OutDir $OutDir
            & "$Root\$UIBin" --smoke-test --url examples/hello/index.html
            if ($LASTEXITCODE -ne 0) { throw "Win11 smoke test failed" }
        }
        "shot" {
            if (-not $Rest -or $Rest.Count -lt 2) {
                throw "usage: tools\devloop.ps1 shot <url> <out.png> [wait-ms]"
            }
            & "$Root\windows-app\build.ps1" -OutDir $OutDir
            $url = $Rest[0]
            $outPng = $Rest[1]
            $waitMs = if ($Rest.Count -ge 3) { $Rest[2] } else { "1500" }
            $p = Start-Process -FilePath "$Root\$UIBin" -ArgumentList @("--url", $url, "--shot", $outPng, "--wait-ms", $waitMs) -Wait -PassThru
            if ($p.ExitCode -ne 0) { throw "Win11 screenshot failed (exit $($p.ExitCode))" }
            if (-not (Test-Path $outPng)) { throw "Win11 screenshot was not created at $outPng" }
            Write-Host "Saved screenshot: $outPng"
        }
        "probe" {
            if (-not $Rest -or $Rest.Count -lt 1) {
                throw "usage: tools\devloop.ps1 probe <url> [uictl flags...]"
            }
            $env:CGO_ENABLED = "0"
            New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
            go build -o $EngineBin ./cmd/chromiumgo-engine
            go build -o $UictlBin ./cmd/chromiumgo-uictl
            $url = $Rest[0]
            $extra = if ($Rest.Count -gt 1) { $Rest[1..($Rest.Count - 1)] } else { @() }
            & "$Root\$UictlBin" --engine "$Root\$EngineBin" --url $url @extra
        }
        "audit" {
            $urls = if ($Rest -and $Rest.Count -gt 0) { $Rest } else {
                @("https://accounts.google.com", "https://www.google.com", "https://meet.google.com", "https://mail.google.com")
            }
            $env:CGO_ENABLED = "0"
            New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
            go build -o $EngineBin ./cmd/chromiumgo-engine
            go build -o $UictlBin ./cmd/chromiumgo-uictl
            foreach ($u in $urls) {
                Write-Host "=== AUDIT $u ===" -ForegroundColor Cyan
                $out = & "$Root\$UictlBin" --engine "$Root\$EngineBin" --url $u --console --network --wait 2s 2>&1
                $out | Where-Object { $_ -match '^tab #|\[error\]|\[warn\]| (4\d\d|5\d\d|0) |Uncaught|TypeError|ReferenceError' } | ForEach-Object { Write-Host $_ }
            }
        }
        "test" {
            $env:CGO_ENABLED = "0"
            go build ./...
            if ($LASTEXITCODE -ne 0) { throw "go build failed" }
            if ($Rest -and $Rest.Count -gt 0) {
                go test -count=1 @Rest
            } else {
                # Skip packages that open listening sockets (httptest/mDNS/AF_UNIX) on Windows
                # so running tests never triggers Windows Defender Firewall prompts.
                $pkgs = go list ./... | Where-Object {
                    $_ -notmatch '/ui/x11$|/media/webrtc$|/ipc/host$|/content$|/browser$|/net/fetch$|/net/ws$|/blink/wpt$|/benchmarks$'
                }
                go test -count=1 $pkgs
            }
            if ($LASTEXITCODE -ne 0) { throw "go test failed" }
        }
        "ship" {
            if (-not $Rest -or $Rest.Count -lt 1) {
                throw "usage: tools\devloop.ps1 ship <commit-message>"
            }
            $msg = $Rest -join " "
            $env:CGO_ENABLED = "0"
            go build ./...
            if ($LASTEXITCODE -ne 0) { throw "go build failed" }
            $pkgs = go list ./... | Where-Object {
                $_ -notmatch '/ui/x11$|/media/webrtc$|/ipc/host$|/content$|/browser$|/net/fetch$|/net/ws$|/blink/wpt$|/benchmarks$'
            }
            go test -count=1 $pkgs
            if ($LASTEXITCODE -ne 0) { throw "go test failed" }
            & "$Root\windows-app\build.ps1" -OutDir $OutDir
            & "$Root\$UIBin" --smoke-test --url examples/hello/index.html
            if ($LASTEXITCODE -ne 0) { throw "Win11 smoke test failed" }
            git add -A
            git diff --cached --quiet
            if ($LASTEXITCODE -ne 0) {
                git commit -m $msg
            } else {
                Write-Host "devloop ship: working tree clean"
            }
            git pull --rebase --autostash origin main
            git push origin main
        }
        default {
            Write-Host "usage: .\tools\devloop.ps1 <command> [args...]"
            Write-Host "  build                  Build chromiumgo-engine.exe + ChromiumGoUI.exe (Win11 WPF XAML + Protobuf)"
            Write-Host "  install                Install ChromiumGo to %LOCALAPPDATA%\Programs\ChromiumGo + Start Menu"
            Write-Host "  watch                  Hot-reload ChromiumGo on .go/.cs/.xaml/.proto saves via air (.air.win11.toml)"
            Write-Host "  stop                   Stop running ChromiumGoUI / chromiumgo-engine processes"
            Write-Host "  run [url]              Build and launch ChromiumGoUI.exe on Windows 11"
            Write-Host "  smoke                  Build and run Win11 protobuf + XAML smoke test"
            Write-Host "  probe <url> [flags]    Headless uictl probe via chromiumgo-engine.exe"
            Write-Host "  test [packages...]     Run CGO_ENABLED=0 go build ./... and go test -count=1"
            Write-Host "  ship <message>         Test, smoke-test Win11, commit, rebase, and push to main"
        }
    }
} finally {
    Pop-Location
}
