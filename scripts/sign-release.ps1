<#
.SYNOPSIS
  Signs Lavisto Desktop Agent binaries and installers with Windows Authenticode (SHA-256 + RFC 3161 timestamp),
  generates SHA256SUMS.txt, updates version.json for GitHub Releases, and signs version.json with Ed25519.

.EXAMPLE
  $env:SIGN_PFX_PATH="C:\certs\lavisto-ev.pfx"
  $env:SIGN_PFX_PASSWORD="..."
  $env:LAVISTO_UPDATE_PRIVATE_KEY_B64="..."
  .\scripts\sign-release.ps1 -Version "2.8.0" -RequireSigning
#>
param(
  [Parameter(Mandatory = $true)][string]$Version,
  [string]$TimestampUrl = "http://timestamp.digicert.com",
  [string]$DistDir = ".\dist",
  [switch]$RequireSigning,
  [switch]$AlreadySigned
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
$authenticodeSigned = $false

if ($AlreadySigned) {
  Write-Host "Verifying pre-applied Authenticode signatures..."
  foreach ($f in $filesToSign) {
    if ((Test-Path $f) -and $signtool) {
      & $signtool.Source verify /pa /v $f
    }
  }
  $authenticodeSigned = $true
} elseif ($pfxPath -and (Test-Path $pfxPath) -and $signtool) {
  Write-Host "Signing release artifacts with Authenticode SHA-256..."
  foreach ($f in $filesToSign) {
    if (Test-Path $f) {
      & $signtool.Source sign /fd SHA256 /tr $TimestampUrl /td SHA256 /f $pfxPath /p $pfxPass /d "Lavisto Desktop Agent $Version" $f
      & $signtool.Source verify /pa /v $f
    }
  }
  $authenticodeSigned = $true
} else {
  if ($RequireSigning) {
    throw "Authenticode code signing was required (-RequireSigning) but SIGN_PFX_PATH or signtool.exe is not configured."
  }
  Write-Warning "SIGN_PFX_PATH or signtool.exe not found — installers are UNSIGNED (Windows SmartScreen will warn until a trusted Authenticode cert or Azure Trusted Signing is configured)."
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

# Update version.json with GitHub Releases URL and verified SHA-256 digests
$releaseUrl = "https://github.com/parsee1-netizen/lavisto-desktop-agent/releases/download/v$Version/Lavisto-Agent-Setup.msi"
$verObj = Get-Content ".\version.json" -Raw | ConvertFrom-Json
$verObj.version = $Version
$verObj | Add-Member -NotePropertyName "downloadUrl" -NotePropertyValue $releaseUrl -Force
$verObj | Add-Member -NotePropertyName "sha256" -NotePropertyValue $msiHash -Force
$verObj | Add-Member -NotePropertyName "exeSha256" -NotePropertyValue $exeHash -Force
$verObj | Add-Member -NotePropertyName "authenticodeSigned" -NotePropertyValue $authenticodeSigned -Force
$verObj | ConvertTo-Json -Depth 4 | Set-Content ".\version.json" -Encoding UTF8

# Cryptographically sign version.json with Ed25519 when private key env var is configured
if ($env:LAVISTO_UPDATE_PRIVATE_KEY_B64 -and $env:LAVISTO_UPDATE_PRIVATE_KEY_B64.Trim().Length -gt 0) {
  Write-Host "Signing version.json with Ed25519 release manifest key..."
  $signArgs = @("run", "./tools/release-sign", "sign-manifest", "-manifest", "version.json", "-key-env", "LAVISTO_UPDATE_PRIVATE_KEY_B64")
  if ($env:LAVISTO_UPDATE_PUBKEY_B64 -and $env:LAVISTO_UPDATE_PUBKEY_B64.Trim().Length -gt 0) {
    $signArgs += @("-expected-pubkey", $env:LAVISTO_UPDATE_PUBKEY_B64.Trim())
  }
  & go @signArgs
} elseif ($RequireSigning) {
  throw "LAVISTO_UPDATE_PRIVATE_KEY_B64 is required to sign version.json."
} else {
  Write-Warning "LAVISTO_UPDATE_PRIVATE_KEY_B64 not set — version.json signature was NOT refreshed."
}

Write-Host "Updated version.json (authenticodeSigned=$authenticodeSigned)."
