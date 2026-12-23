# Redo the 3 games that failed or were blocked in the first apply: Thief The Dark Project Remastered,
# Fire Emblem Three Houses, Octopath Traveler 0.
#   & "E:\Projects\Switch Library Manager\repo\scripts\switch-stuff-fix3.ps1"
# Steps: copy the new prod.keys (v23.5.0) into the library, copy the two fresh RARs from E:\Downloads,
# move the old truncated Fire Emblem base NSP and Octopath XCI to _to_delete (moved, not deleted),
# extract the RARs, print the plan, ask y/n, then apply. Output goes to testdata\switch-stuff-fix3-*.txt.
# Close the Switch Library Manager window first (it locks the database).
$ErrorActionPreference = "Stop"
$repo   = Split-Path -Parent $PSScriptRoot
$exe    = Join-Path $repo "src\build\bin\switch-library-manager.exe"
$folder = "F:\Switch stuff"
$out    = "E:\Projects\Switch Library Manager\testdata"
$stamp  = Get-Date -Format "yyyyMMdd-HHmmss"
$newKeysSrc = "E:\Downloads\Keys-23.5.0\prod.keys"
$keysDir = Join-Path $folder "Tools & Utilities\prod 23.5.0"
$keys    = Join-Path $keysDir "prod.keys"
$trash   = Join-Path $folder "_to_delete"
$stage   = Join-Path $folder "Archives to extract"

if (-not (Test-Path -LiteralPath $exe)) { throw "Not built yet: $exe (run wails build)" }
if (Get-Process -Name "switch-library-manager" -ErrorAction SilentlyContinue) {
    throw "Close the Switch Library Manager window first (it locks the database)."
}
New-Item -ItemType Directory -Force -Path $out, $keysDir, $trash, $stage | Out-Null
$statusFile = Join-Path $out "switch-stuff-fix3-status.txt"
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
    $o = Join-Path $out "switch-stuff-fix3-$Label-$stamp.txt"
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

# 1. keys
if (-not (Test-Path -LiteralPath $newKeysSrc)) { throw "New keys not found: $newKeysSrc" }
Copy-Item -LiteralPath $newKeysSrc -Destination $keys -Force
Write-Host "Keys copied to $keys"

# 2. fresh archives
$rars = @(Get-ChildItem -LiteralPath "E:\Downloads" -File |
    Where-Object { $_.Extension -eq ".rar" -and ($_.Name -like "*Fire Emblem*Three Houses*" -or $_.Name -like "OCTOPATH TRAVELER 0*") })
if ($rars.Count -eq 0) { throw "No Fire Emblem / Octopath RARs found in E:\Downloads" }
$gb = [math]::Round((($rars | Measure-Object -Property Length -Sum).Sum) / 1GB, 1)
Write-Host ("Copying {0} RAR file(s), {1} GB, into {2}" -f $rars.Count, $gb, $stage)
foreach ($r in $rars) { Copy-Item -LiteralPath $r.FullName -Destination $stage -Force }

# 2b. set aside the other leftover game archives (their NSPs were already merged into XCIs and the sources
#     are gone, so unpacking them again would only rebuild duplicates). Moved, not deleted.
$aside = Join-Path $folder "_archives_leftover"
New-Item -ItemType Directory -Force -Path $aside | Out-Null
$freshNames = @($rars | ForEach-Object { $_.Name })
Get-ChildItem -LiteralPath $stage -File -ErrorAction SilentlyContinue |
    Where-Object { ($_.Extension -in ".rar", ".zip", ".7z") -and ($freshNames -notcontains $_.Name) } |
    ForEach-Object { Move-Item -LiteralPath $_.FullName -Destination (Join-Path $aside $_.Name) -Force }
Get-ChildItem -LiteralPath $folder -File -ErrorAction SilentlyContinue |
    Where-Object { $_.Extension -in ".rar", ".zip", ".7z" } |
    ForEach-Object { Move-Item -LiteralPath $_.FullName -Destination (Join-Path $aside $_.Name) -Force }
Get-ChildItem -LiteralPath $stage -File -Filter "*.part" -ErrorAction SilentlyContinue | ForEach-Object { Move-Item -LiteralPath $_.FullName -Destination (Join-Path $aside $_.Name) -Force }

# 3. move the old bad files aside (moved, not deleted)
$old = @(Get-ChildItem -LiteralPath $folder -Recurse -File -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -notlike "*\_to_delete\*" -and (
        ($_.Name -like "*010055D009F78000*v0*Base*.nsp") -or ($_.Name -like "OCTOPATH TRAVELER 0*01005270232F2000*.xci") ) })
foreach ($f in $old) {
    Write-Host ("Moving old file to _to_delete: " + $f.FullName)
    Move-Item -LiteralPath $f.FullName -Destination (Join-Path $trash $f.Name) -Force
}

# 4. extract
Set-Status "EXTRACTING"
Invoke-Slm -ExtraArgs @("--apply", "--only", "zz-extract-only-nothing-matches-this") -Label "extract"
Set-Status "EXTRACT DONE"

# 5. plan, then ask
Set-Status "PLANNING"
Invoke-Slm -ExtraArgs @("--plan") -Label "plan"
Set-Status "PLAN DONE (output: switch-stuff-fix3-plan-$stamp.txt)"
$answer = Read-Host "Apply this plan? (y/n)"
if ($answer.Trim().ToLower() -ne "y") {
    Set-Status "STOPPED at plan (not applied)"
    Write-Host "Not applied."
    return
}
Set-Status "APPLYING"
Invoke-Slm -ExtraArgs @("--apply") -Label "apply"
Set-Status "APPLY DONE (output: switch-stuff-fix3-apply-$stamp.txt)"
Write-Host "Done. Removed files are in $trash (nothing was hard-deleted)."
