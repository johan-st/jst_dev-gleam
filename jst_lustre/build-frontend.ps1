#requires -Version 7.4
param([Parameter(Mandatory)][string]$OutDir)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$OutDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
Push-Location -LiteralPath $PSScriptRoot
try {
    # On Windows the Erlang downloader can reject a certificate trusted by
    # the system. Match the binary and checksum in lustre_dev_tools 1.7.0.
    if ($IsWindows -and [Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq 'X64' -and
        (Select-String -Quiet -SimpleMatch 'name = "lustre_dev_tools", version = "1.7.0"' -Path manifest.toml)) {
        $tool = 'build/.lustre/bin/tailwind'
        $hash = 'EF2FE367DAA8204CB186796C1833FAEE81A5B20E4C80E533F7A3B3DCC7DB6C54'
        if (!(Test-Path -LiteralPath $tool)) {
            $url = 'https://github.com/tailwindlabs/tailwindcss/releases/download/v3.4.1/tailwindcss-windows-x64.exe'
            $bytes = (Invoke-WebRequest -Uri $url -TimeoutSec 120).Content
            if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)) -ne $hash) {
                throw 'Tailwind download failed the Lustre checksum check.'
            }
            $null = New-Item -ItemType Directory -Force -Path (Split-Path -Parent $tool)
            [IO.File]::WriteAllBytes((Join-Path $PWD $tool), $bytes)
        }
        if ((Get-FileHash -LiteralPath $tool).Hash -ne $hash) { throw 'Unexpected Tailwind binary.' }
    }
    gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css "--outdir=$OutDir"
    foreach ($file in 'jst_lustre.min.css','jst_lustre.min.mjs') {
        if (!(Test-Path -LiteralPath "$OutDir/$file") -or !(Get-Item -LiteralPath "$OutDir/$file").Length) {
            throw "Lustre did not produce $file."
        }
    }
} finally {
    Pop-Location
}
