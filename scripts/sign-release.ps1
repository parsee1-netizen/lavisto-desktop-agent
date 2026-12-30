<#
.SYNOPSIS
  Signs Lavisto Desktop Agent binaries and installers with Windows Authenticode (SHA-256 + RFC 3161 timestamp)
  and generates SHA256SUMS.txt + verified version.json metadata.

.EXAMPLE
  $env:SIGN_PFX_PATH="C:\certs\lavisto-ev.pfx"
  $env:SIGN_PFX_PASSWORD="..."
  .\scripts\sign-release.ps1 -Version "2.8.0"
#>
param(
  [Parameter(Mandatory = $true)][string]$Version,
  [string]$TimestampUrl = "http://timestamp.digicert.com",
  [string]$DistDir = ".\dist"
)

$ErrorActionPreference = "Stop"

$filesToSign = @(
  (Join-Path $DistDir "LavistoAgent.exe"),
  (Join-Path $DistDir "Lavisto-Agent-Setup.msi"),
  (Join-Path $DistDir "Lavisto-Agent-Setup.exe")
)

$signtool = Get-Command signtool.exe -ErrorAction SilentlyContinue
$pfxPath = $env:SIGN_PFX_PATH
$pfxPass = $env:SIGN_PFX_PASSWORD

if ($pfxPath -and (Test-Path $pfxPath) -and $signtool) {
  Write-Host "Signing release artifacts with Authenticode SHA-256..."
  foreach ($f in $filesToSign) {
    if (Test-Path $f) {
      & $signtool.Source sign /fd SHA256 /tr $TimestampUrl /td SHA256 /f $pfxPath /p $pfxPass /d "Lavisto Desktop Agent $Version" $f
      & $signtool.Source verify /pa /v $f
    }
  }
} else {
  Write-Warning "SIGN_PFX_PATH or signtool.exe not found — skipping Authenticode signing and generating SHA-256 checksums only."
}

# Generate SHA256SUMS.txt in canonical order (MSI, EXE, binary)
$hashFiles = @(
  (Join-Path $DistDir "Lavisto-Agent-Setup.msi"),
  (Join-Path $DistDir "Lavisto-Agent-Setup.exe"),
  (Join-Path $DistDir "LavistoAgent.exe")
)
$sums = @()
$msiHash = ""
$exeHash = ""
foreach ($f in $hashFiles) {
  if (Test-Path $f) {
    $hash = (Get-FileHash -Path $f -Algorithm SHA256).Hash.ToLower()
    $name = Split-Path $f -Leaf
    $sums += "$hash  $name"
    if ($name -eq "Lavisto-Agent-Setup.msi") { $msiHash = $hash }
    if ($name -eq "Lavisto-Agent-Setup.exe") { $exeHash = $hash }
  }
}
$sums -join "`n" | Set-Content -Path ".\SHA256SUMS.txt" -Encoding UTF8
Write-Host "Wrote SHA256SUMS.txt (MSI SHA-256: $msiHash)"

# Update version.json with verified SHA-256 digests
$verObj = Get-Content ".\version.json" -Raw | ConvertFrom-Json
$verObj.version = $Version
$verObj | Add-Member -NotePropertyName "sha256" -NotePropertyValue $msiHash -Force
$verObj | Add-Member -NotePropertyName "exeSha256" -NotePropertyValue $exeHash -Force
$verObj | ConvertTo-Json -Depth 4 | Set-Content ".\version.json" -Encoding UTF8
Write-Host "Updated version.json with SHA-256 digests."
