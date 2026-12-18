# Start a loopback-only, disposable Scion site. No Fly or shared NATS connection.
[CmdletBinding()]
param([switch]$Rebuild)
$ErrorActionPreference = 'Stop'
$previous = $env:JST_ACCESS_REVIEW
Push-Location -LiteralPath $PSScriptRoot
try {
    Set-Location -LiteralPath jst_lustre
    if ($Rebuild -or !(Test-Path -LiteralPath 'priv/static/jst_lustre.min.mjs') -or !(Test-Path -LiteralPath 'priv/static/jst_lustre.min.css')) {
        gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css --outdir=./priv/static
        if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed.' }
    }
    foreach ($asset in 'jst_lustre.min.mjs','jst_lustre.min.css') {
        if (!(Test-Path -LiteralPath "priv/static/$asset")) { throw "Missing $asset" }
    }
    $env:JST_ACCESS_REVIEW = (Resolve-Path -LiteralPath 'priv/static').Path
    Set-Location -LiteralPath '../server'
    go test -count=1 -v -timeout 125m ./web -run '^TestAccessReview$'
    if ($LASTEXITCODE -ne 0) { throw 'The local preview exited with an error.' }
} finally {
    $env:JST_ACCESS_REVIEW = $previous
    Pop-Location
}
