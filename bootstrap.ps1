#requires -Version 7.4
# Create a fresh, persistent loopback instance or start an existing one.
[CmdletBinding(DefaultParameterSetName='New')]
param(
    [ValidatePattern('^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$')]
    [string]$Name = 'local',
    [Parameter(ParameterSetName='Start', Mandatory)][switch]$Start,
    [Parameter(ParameterSetName='New')][ValidateRange(1,65535)][int]$Port = 18410,
    [Parameter(ParameterSetName='New')][string]$Username = 'johan-st',
    [Parameter(ParameterSetName='New')][string]$SourceContext,
    [Parameter(ParameterSetName='New')][string]$LinksFile
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$instances = Join-Path $PSScriptRoot '.instances'
$destination = Join-Path $instances $Name
$binary = if ($IsWindows) { 'run-app.exe' } else { 'run-app' }

if ($Start) {
    if (!(Test-Path -LiteralPath "$destination/.env") -or !(Test-Path -LiteralPath "$destination/data")) {
        throw "No initialized instance named $Name."
    }
    # Do not let a production shell override the local .env (including its loopback binding).
    $startInfo = [System.Diagnostics.ProcessStartInfo]::new((Join-Path $destination $binary), '-local')
    $startInfo.WorkingDirectory = $destination
    $startInfo.UseShellExecute = $false
    foreach ($key in @($startInfo.Environment.Keys)) {
        if ($key -match '^(FLY_|NATS_|NTFY_|PHOS_|SCION_|JST_|PASSWORD_PEPPER_|JWT_SECRET$|PORT$|PRIMARY_REGION$)') {
            $null = $startInfo.Environment.Remove($key)
        }
    }
    $app = [System.Diagnostics.Process]::Start($startInfo)
    $app.WaitForExit()
    if ($app.ExitCode -ne 0) { throw "Local server exited with code $($app.ExitCode)." }
    return
}
if (Test-Path -LiteralPath $destination) { throw "$Name already exists. Use -Start or choose a new name." }
if ($SourceContext -and $LinksFile) { throw 'Choose either -SourceContext or -LinksFile.' }

function Read-SiteRecord([string]$Bucket, [string]$Key) {
    if ($Key -notmatch '^[0-9a-f-]{36}$') { throw "Unexpected key in $Bucket." }
    $raw = nats --context $SourceContext --timeout 10s kv get $Bucket $Key --raw
    $record = $raw | ConvertFrom-Json
    if ($record.id -ne $Key) { throw "Invalid record in $Bucket." }
    return $record
}

$series = Get-Content -Raw -LiteralPath "$PSScriptRoot/articles/hnefatafl/series.json" | ConvertFrom-Json
$links = @()
if ($SourceContext) {
    # Resolve the original owner from a known article, independent of the new login.
    # These are read-only KV operations. There is no remote destination option.
    $anchor = Read-SiteRecord article $series[0].id
    $owner = $anchor.owner
    if (!$owner -or $anchor.author -cne 'johan-st' -or $anchor.slug -cne $series[0].slug) {
        throw 'Cannot identify the expected source author.'
    }
    $posts = @(foreach ($id in (nats --context $SourceContext --timeout 10s kv ls article --names)) {
        $post = Read-SiteRecord article $id
        if ($post.owner -eq $owner -or (!$post.owner -and $post.author -ceq 'johan-st')) { $post }
    })
    $links = @(foreach ($id in (nats --context $SourceContext --timeout 10s kv ls url_short --names)) {
        $link = Read-SiteRecord url_short $id
        if ($link.createdBy -eq $owner) { $link }
    })
} else {
    $posts = @(Get-Content -Raw -LiteralPath "$PSScriptRoot/preview/articles.json" | ConvertFrom-Json)
    $posts += @(foreach ($draft in $series) {
        $source = Get-Content -Raw -LiteralPath "$PSScriptRoot/articles/hnefatafl/$($draft.slug).md"
        $parts = $source.Trim().Replace([string][char]13, '') -split '\n\n',4
        if ($parts.Length -ne 4 -or !$parts[0].StartsWith('# ')) { throw "Invalid draft $($draft.slug)." }
        @{
            id=$draft.id; slug=$draft.slug; tags=$draft.tags; author='johan-st'; published_at=0
            title=$parts[0].Substring(2); subtitle=$parts[1]; leading=$parts[2]; content=$parts[3]
        }
    })
    if ($LinksFile) {
        $links = @(Get-Content -Raw -LiteralPath $LinksFile | ConvertFrom-Json)
        foreach ($link in $links) {
            if ($null -eq $link.isActive) { $link | Add-Member -NotePropertyName isActive -NotePropertyValue $true }
        }
    }
}

$null = New-Item -ItemType Directory -Force -Path $instances
$work = (New-Item -ItemType Directory -Path (Join-Path $instances ([guid]::NewGuid().ToString()))).FullName
Push-Location -LiteralPath $PSScriptRoot
try {
    Set-Location jst_lustre
    gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css "--outdir=$work/compiled"
    Set-Location ../server
    # Embed the production frontend without touching tracked assets or another server.
    $files = @{}
    foreach ($file in 'jst_lustre.min.css','jst_lustre.min.mjs') {
        $files[(Join-Path $PWD "web/static/$file")] = (Resolve-Path "$work/compiled/$file").Path
    }
    @{Replace=$files} | ConvertTo-Json | Set-Content -Encoding utf8NoBOM "$work/overlay.json"
    go build -mod=readonly "-overlay=$work/overlay.json" -o "$work/$binary" .
    $seeder = if ($IsWindows) { "$work/bootstrap.exe" } else { "$work/bootstrap" }
    go build -mod=readonly -o $seeder ./cmd/bootstrap
    $password = $env:JST_SEED_PASSWORD
    if (!$password) { $password = Read-Host -MaskInput 'Password for the new administrator' }
    $inputData = @{ username=$Username; password=$password; articles=$posts; links=$links }
    $inputData | ConvertTo-Json -Depth 10 -Compress | & $seeder -dir "$work/instance" -port $Port
    Move-Item -LiteralPath "$work/$binary" -Destination "$work/instance"
    [System.IO.Directory]::Move("$work/instance", $destination)
    Write-Output "Start http://127.0.0.1:$Port with ./bootstrap.ps1 -Name $Name -Start"
} finally {
    Pop-Location
    if ((Split-Path -Parent $work) -eq $instances -and (Split-Path -Leaf $work) -match '^[a-f0-9-]{36}$') {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}
