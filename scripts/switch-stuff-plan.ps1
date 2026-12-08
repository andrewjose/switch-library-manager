# F:\Switch stuff: unpack every archive first, then print the full plan. Changes nothing after that.
#   & "E:\Projects\Switch Library Manager\repo\scripts\switch-stuff-plan.ps1"
# Step 1 lists the archives and asks before extracting. Extracted archives are moved to
# _to_delete (never deleted); the files inside are written next to the archive.
# Step 2 is the dry-run plan only. Applying it is a separate step after you have reviewed it.
# Close the Switch Library Manager window first (it locks the database).
# -Yes skips the y/n question (unattended run). Progress is written to testdata\switch-stuff-status.txt.
param([switch]$Yes)
$ErrorActionPreference = "Stop"
$repo   = Split-Path -Parent $PSScriptRoot
$exe    = Join-Path $repo "src\build\bin\switch-library-manager.exe"
$keys   = "F:\Switch stuff\Tools & Utilities\prod 22.5.0\prod.keys"
$folder = "F:\Switch stuff"
$out    = "E:\Projects\Switch Library Manager\testdata"
$stamp  = Get-Date -Format "yyyyMMdd-HHmmss"

if (-not (Test-Path -LiteralPath $exe)) { throw "Not built yet: $exe (run wails build)" }
if (Get-Process -Name "switch-library-manager" -ErrorAction SilentlyContinue) {
    throw "Close the Switch Library Manager window first (it locks the database)."
}
New-Item -ItemType Directory -Force -Path $out | Out-Null
$statusFile = Join-Path $out "switch-stuff-status.txt"
function Set-Status([string]$Line) {
    Add-Content -LiteralPath $statusFile -Value ((Get-Date -Format "yyyy-MM-dd HH:mm:ss") + "  " + $Line)
}
Set-Content -LiteralPath $statusFile -Value ""
Set-Status "STARTED run $stamp"
trap {
    Set-Status ("FAILED: " + $_.Exception.Message)
    break
}

function Invoke-Slm([string[]]$ExtraArgs, [string]$Label) {
    $o = Join-Path $out "switch-stuff-$Label-$stamp.txt"
    $argList = @("-m", "console", "-f", ('"' + $folder + '"'), "--keys", ('"' + $keys + '"')) + $ExtraArgs
    Start-Process -FilePath $exe -ArgumentList $argList -Wait -NoNewWindow `
        -RedirectStandardOutput $o -RedirectStandardError ($o + ".err")
    Get-Content -LiteralPath $o
    if ((Test-Path -LiteralPath ($o + ".err")) -and ((Get-Item -LiteralPath ($o + ".err")).Length -gt 0)) {
        Write-Host "--- messages ---"
        Get-Content -LiteralPath ($o + ".err")
    }
    Write-Host "(saved to $o)"
}

# Step 1: archives
$archives = @(Get-ChildItem -LiteralPath $folder -Recurse -File -ErrorAction SilentlyContinue |
    Where-Object { ($_.Extension -in ".zip", ".rar", ".7z") -and ($_.FullName -notlike "*\_to_delete\*") })
if ($archives.Count -eq 0) {
    Write-Host "No archives found in $folder."
} else {
    $bytes = ($archives | Measure-Object -Property Length -Sum).Sum
    $freeGb = [math]::Round((Get-PSDrive -Name $folder.Substring(0, 1)).Free / 1GB, 1)
    Write-Host ""
    Write-Host ("Found {0} archive file(s), {1} GB. Free space on {2}: {3} GB." -f $archives.Count, [math]::Round($bytes / 1GB, 1), $folder.Substring(0, 2), $freeGb)
    foreach ($a in ($archives | Sort-Object FullName)) {
        Write-Host ("  {0}  ({1} GB)" -f $a.FullName.Substring($folder.Length + 1), [math]::Round($a.Length / 1GB, 2))
    }
    if (($bytes / 1GB) * 1.1 -gt $freeGb) {
        Write-Host "WARNING: free space looks smaller than the archives; extraction may run out of room."
    }
    Write-Host "Archives the library already holds (same name and size) are skipped; the rest are unpacked."
    $answer = "y"
    if (-not $Yes) { $answer = Read-Host "Extract all of these now? (y/n)" }
    if ($answer.Trim().ToLower() -eq "y") {
        Write-Host "Extracting (this can take a long time for big archives)..."
        Set-Status ("EXTRACTING {0} archive(s), {1} GB" -f $archives.Count, [math]::Round($bytes / 1GB, 1))
        Invoke-Slm -ExtraArgs @("--apply", "--only", "zz-extract-only-nothing-matches-this") -Label "extract"
        Set-Status "EXTRACT DONE (output: switch-stuff-extract-$stamp.txt)"
    } else {
        Write-Host "Skipped extraction; the plan will only list the archives."
    }
}

# Step 2: full plan (dry run)
Write-Host ""
Write-Host "=== Full plan for $folder (nothing changes) ==="
Set-Status "PLANNING"
Invoke-Slm -ExtraArgs @("--plan") -Label "plan"
Set-Status "PLAN DONE (output: switch-stuff-plan-$stamp.txt)"
Write-Host ""
Write-Host "Review the plan above. Nothing has been merged or removed."
