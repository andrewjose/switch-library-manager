# F:\Switch stuff: apply the full plan (merge into XCI, trim, move covered/duplicate files to _to_delete).
#   & "E:\Projects\Switch Library Manager\repo\scripts\switch-stuff-apply.ps1"
# Run after reviewing switch-stuff-plan-*.txt. Nothing is hard-deleted; removals go to _to_delete.
# Close the Switch Library Manager window first (it locks the database).
# Progress is written to testdata\switch-stuff-apply-status.txt, output to testdata\switch-stuff-apply-<stamp>.txt.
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
$statusFile = Join-Path $out "switch-stuff-apply-status.txt"
function Set-Status([string]$Line) {
    Add-Content -LiteralPath $statusFile -Value ((Get-Date -Format "yyyy-MM-dd HH:mm:ss") + "  " + $Line)
}
Set-Content -LiteralPath $statusFile -Value ""
Set-Status "STARTED run $stamp"
trap {
    Set-Status ("FAILED: " + $_.Exception.Message)
    break
}

$freeGb = [math]::Round((Get-PSDrive -Name $folder.Substring(0, 1)).Free / 1GB, 1)
Write-Host ("Free space on {0}: {1} GB (the plan writes about 536 GiB)." -f $folder.Substring(0, 2), $freeGb)
Set-Status ("APPLYING, free space {0} GB" -f $freeGb)

$o = Join-Path $out "switch-stuff-apply-$stamp.txt"
$argList = @("-m", "console", "-f", ('"' + $folder + '"'), "--keys", ('"' + $keys + '"'), "--apply")
Start-Process -FilePath $exe -ArgumentList $argList -Wait -NoNewWindow `
    -RedirectStandardOutput $o -RedirectStandardError ($o + ".err")
Get-Content -LiteralPath $o
if ((Test-Path -LiteralPath ($o + ".err")) -and ((Get-Item -LiteralPath ($o + ".err")).Length -gt 0)) {
    Write-Host "--- messages ---"
    Get-Content -LiteralPath ($o + ".err")
}
Set-Status "APPLY DONE (output: switch-stuff-apply-$stamp.txt)"
Write-Host "(saved to $o)"
Write-Host "Done. Removed files are in $folder\_to_delete (nothing was hard-deleted)."
