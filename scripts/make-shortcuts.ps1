# Builds the app (if needed) and creates Desktop shortcuts.
# Run from anywhere:  powershell -ExecutionPolicy Bypass -File scripts\make-shortcuts.ps1
# Options: -Rebuild forces a rebuild. Nothing is deleted or moved by this script.
param([switch]$Rebuild)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$src = Join-Path $repo 'src'
$exe = Join-Path $src 'build\bin\switch-library-manager.exe'

if ($Rebuild -or -not (Test-Path $exe)) {
    Push-Location $src
    try {
        if (Get-Command wails -ErrorAction SilentlyContinue) {
            wails generate module
            wails build
        } else {
            Write-Host 'wails not found; using go build'
            New-Item -ItemType Directory -Force -Path (Join-Path $src 'build\bin') | Out-Null
            go build -tags 'desktop,production' -ldflags '-H windowsgui' -o $exe .
        }
    } finally {
        Pop-Location
    }
}
if (-not (Test-Path $exe)) { throw "Build did not produce $exe" }

$desktop = [Environment]::GetFolderPath('Desktop')
$shell = New-Object -ComObject WScript.Shell

$gui = $shell.CreateShortcut((Join-Path $desktop 'Switch Library Manager.lnk'))
$gui.TargetPath = $exe
$gui.WorkingDirectory = Split-Path -Parent $exe
$gui.Save()

# Dry-run planner in a console window (changes nothing; pass --apply yourself to run it).
$plan = $shell.CreateShortcut((Join-Path $desktop 'SLM Library Plan (dry run).lnk'))
$plan.TargetPath = 'powershell.exe'
$plan.Arguments = '-NoExit -Command "& ''' + $exe + ''' -m console --plan"'
$plan.WorkingDirectory = Split-Path -Parent $exe
$plan.Save()

# Command-line helper: asks plan/extract/apply and a folder, offers to extract archives before planning.
$cli = $shell.CreateShortcut((Join-Path $desktop 'SLM Library CLI.lnk'))
$cli.TargetPath = 'powershell.exe'
$cli.Arguments = '-NoExit -ExecutionPolicy Bypass -File "' + (Join-Path $PSScriptRoot 'slm.ps1') + '"'
$cli.WorkingDirectory = $repo
$cli.Save()

# Inbox to XCI library: plan, extract, apply using the folders saved in Settings > Library pipeline.
$inbox = $shell.CreateShortcut((Join-Path $desktop 'SLM Inbox to XCI.lnk'))
$inbox.TargetPath = 'powershell.exe'
$inbox.Arguments = '-NoExit -ExecutionPolicy Bypass -File "' + (Join-Path $PSScriptRoot 'inbox.ps1') + '"'
$inbox.WorkingDirectory = $repo
$inbox.Save()

Write-Host "Created shortcuts on $desktop"
Write-Host "Exe: $exe"
