# Build the offline reader with the same renderer as the site.
#requires -Version 7.4
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
Push-Location -LiteralPath "$PSScriptRoot/../.."
try {
    $out = Join-Path $PWD 'build/tafl-series'
    New-Item -ItemType Directory -Force -Path $out | Out-Null
    Set-Location jst_lustre
    gleam build --target javascript
    ./build-frontend.ps1 -OutDir "$out/compiled"
    Set-Location ..
    node articles/hnefatafl/reader.mjs
    Compress-Archive -LiteralPath $PSScriptRoot,"$out/Hnefatafl.html" -DestinationPath "$out/Hnefatafl-series.zip" -Force
    Write-Output "Reader and archive created in $out"
} finally {
    Pop-Location
}
