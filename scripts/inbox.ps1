# Inbox to XCI library. Fully offline.
#
#   inbox.ps1                      asks what to do
#   inbox.ps1 -Keys "path\prod.keys"
#
# Uses the Inbox folder and Library XCI folder saved in Switch Library Manager
# (Settings > Library pipeline). Drop dumps, updates, DLC and archives into the
# inbox, run this, and finished XCIs end up in the library folder. Archives are
# kept while extracting; sources and extracted archives are moved to the trash
# folder (_to_delete) on apply, never deleted. Nothing is applied without a y.
param(
    [string]$Keys
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $repo 'src\build\bin\switch-library-manager.exe'
$outDir = Join-Path $repo 'src\build\bin\console-output'

if (-not (Test-Path -LiteralPath $exe)) {
    throw "Not built yet: $exe. Run scripts\make-shortcuts.ps1 -Rebuild first."
}
if (Get-Process -Name 'switch-library-manager' -ErrorAction SilentlyContinue) {
    throw 'Close the Switch Library Manager window first (it locks the database).'
}

New-Item -ItemType Directory -Force -Path $outDir | Out-Null

function Invoke-Inbox {
    param([string[]]$ExtraArgs, [string]$Label)
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $outFile = Join-Path $outDir ("$stamp-inbox-$Label.txt")
    $errFile = Join-Path $outDir ("$stamp-inbox-$Label.err.txt")
    $argList = @('-m', 'console', '--inbox')
    if ($Keys) { $argList += @('--keys', ('"' + $Keys + '"')) }
    $argList += $ExtraArgs
    Start-Process -FilePath $exe -ArgumentList $argList -Wait -NoNewWindow `
        -RedirectStandardOutput $outFile -RedirectStandardError $errFile
    if (Test-Path -LiteralPath $outFile) { Get-Content -LiteralPath $outFile }
    if ((Test-Path -LiteralPath $errFile) -and ((Get-Item -LiteralPath $errFile).Length -gt 0)) {
        Write-Host '--- messages ---'
        Get-Content -LiteralPath $errFile
    }
    Write-Host "(saved to $outFile)"
}

Write-Host 'Inbox to XCI library'
Write-Host 'Uses the inbox and library folders saved in Settings > Library pipeline.'
Write-Host ''
Write-Host '=== Step 1: plan what is already in the inbox (nothing changes) ==='
Invoke-Inbox -ExtraArgs @('--plan') -Label 'plan'

Write-Host ''
$extract = Read-Host 'Extract archives in the inbox so the plan can see inside them? Archives are kept. (y/n)'
if ($extract.Trim().ToLower() -eq 'y') {
    Write-Host '=== Step 2: extract, then plan again (this can take a while) ==='
    Invoke-Inbox -ExtraArgs @('--extract', '--plan') -Label 'extract-plan'
}

Write-Host ''
$go = Read-Host 'Apply now? Merges into the library XCI folder, moves used files to _to_delete. (y/n)'
if ($go.Trim().ToLower() -eq 'y') {
    Write-Host '=== Applying ==='
    Invoke-Inbox -ExtraArgs @('--apply') -Label 'apply'
} else {
    Write-Host 'Nothing applied.'
}
