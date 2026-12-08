# Command-line front end for the Switch Library Manager pipeline. Fully offline.
#
#   slm.ps1 plan    <folder> [-Only "Game"] [-Keys "path\prod.keys"]
#   slm.ps1 extract <folder>                    (unpack archives only, nothing else)
#   slm.ps1 apply   <folder> [-Only "Game"] [-Keys "path\prod.keys"]
#   slm.ps1                                     (asks for the verb and folder)
#
# plan and apply look for .zip/.rar/.7z archives first. If any are found they are listed
# and you are asked whether to extract them BEFORE the plan, so the plan can see the files
# inside. Archives that were extracted are moved to _to_delete, never deleted.
# The exe is a GUI build, so output is captured to a file and printed here.
param(
    [string]$Verb,
    [string]$Folder,
    [string]$Only,
    [string]$Keys
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $repo 'src\build\bin\switch-library-manager.exe'
$outDir = Join-Path $repo 'src\build\bin\console-output'
$defaultKeys = 'F:\Switch stuff\Tools & Utilities\prod 22.5.0\prod.keys'

if (-not (Test-Path -LiteralPath $exe)) {
    throw "Not built yet: $exe. Run scripts\make-shortcuts.ps1 -Rebuild first."
}
if (Get-Process -Name 'switch-library-manager' -ErrorAction SilentlyContinue) {
    throw 'Close the Switch Library Manager window first (it locks the database).'
}

if (-not $Verb) { $Verb = Read-Host 'What to do? (plan / extract / apply)' }
if (-not $Folder) { $Folder = Read-Host 'Folder to work on' }
$Verb = $Verb.Trim().ToLower()
if (@('plan', 'extract', 'apply') -notcontains $Verb) { throw "Unknown verb '$Verb' (use plan, extract or apply)." }
$Folder = $Folder.Trim().Trim('"')
if (-not (Test-Path -LiteralPath $Folder -PathType Container)) { throw "Folder not found: $Folder" }

if (-not $Keys -and (Test-Path -LiteralPath $defaultKeys)) { $Keys = $defaultKeys }

New-Item -ItemType Directory -Force -Path $outDir | Out-Null

function Invoke-Slm {
    param([string[]]$ExtraArgs, [string]$Label)
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $outFile = Join-Path $outDir ("$stamp-$Label.txt")
    $errFile = Join-Path $outDir ("$stamp-$Label.err.txt")
    $argList = @('-m', 'console', '-f', ('"' + $Folder + '"'))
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

function Find-Archives {
    Get-ChildItem -LiteralPath $Folder -Recurse -File -ErrorAction SilentlyContinue |
        Where-Object {
            ($_.Extension -in '.zip', '.rar', '.7z') -and
            ($_.FullName -notlike '*\_to_delete\*')
        }
}

function Invoke-ExtractStep {
    $archives = @(Find-Archives)
    if ($archives.Count -eq 0) { return }
    $totalGb = [math]::Round((($archives | Measure-Object -Property Length -Sum).Sum / 1GB), 2)
    Write-Host ''
    Write-Host ("Found {0} archive file(s), {1} GB:" -f $archives.Count, $totalGb)
    foreach ($a in $archives) {
        Write-Host ("  {0}  ({1} GB)" -f $a.Name, [math]::Round($a.Length / 1GB, 2))
    }
    Write-Host 'Extracting them first lets the plan see the games inside.'
    Write-Host 'Extracted archives are moved to _to_delete (nothing is deleted).'
    $answer = Read-Host 'Extract now? (y/n)'
    if ($answer.Trim().ToLower() -eq 'y') {
        Write-Host 'Extracting (this can take a while for big archives)...'
        # Unpack runs before the planner, so an --only text that no action mentions
        # skips every merge/trash/trim action: archives are extracted and moved to
        # _to_delete, nothing else happens.
        Invoke-Slm -ExtraArgs @('--apply', '--only', 'zz-extract-only-nothing-matches-this') -Label 'extract'
    } else {
        Write-Host 'Skipping extraction; the plan will only list the archives.'
    }
}

$onlyArgs = @()
if ($Only) { $onlyArgs = @('--only', ('"' + $Only + '"')) }

switch ($Verb) {
    'extract' {
        $archives = @(Find-Archives)
        if ($archives.Count -eq 0) { Write-Host 'No archives found.'; break }
        Invoke-ExtractStep
    }
    'plan' {
        Invoke-ExtractStep
        Write-Host ''
        Write-Host '=== Plan (nothing changes) ==='
        Invoke-Slm -ExtraArgs (@('--plan') + $onlyArgs) -Label 'plan'
    }
    'apply' {
        Invoke-ExtractStep
        Write-Host ''
        Write-Host '=== Plan (nothing changes yet) ==='
        Invoke-Slm -ExtraArgs (@('--plan') + $onlyArgs) -Label 'plan'
        $go = Read-Host 'Apply this plan now? (y/n)'
        if ($go.Trim().ToLower() -eq 'y') {
            Write-Host '=== Applying ==='
            Invoke-Slm -ExtraArgs (@('--apply') + $onlyArgs) -Label 'apply'
        } else {
            Write-Host 'Nothing applied.'
        }
    }
}
