# Run from this checkout with PowerShell 7.4+ and Go 1.26. Keep all generated
# source, overlays and fresh results in a new ignored build directory.
param(
    [ValidateSet('all','clocks','longclock','equal','d1','d2','d3','difficulty','followup','tree','probe','recovery','history','check')]
    [string[]]$Suite = @('all')
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$lab = $PSScriptRoot
$repo = (Resolve-Path "$lab/../../..").Path
$revision = '68247b69ad1a11bb971865bf06bcf4991c5fc6b3'
$work = (New-Item -ItemType Directory -Path "$repo/build/tafl-$(Get-Random)").FullName
$out = (New-Item -ItemType Directory -Path "$work/results").FullName
Write-Output "Results $out"
git -C $repo archive --format=tar --output="$work/code.tar" $revision server
tar -xf "$work/code.tar" -C $work
$src = "$work/server/games/hnefatafl"
$oldOut = $env:TAFL_OUT
$oldTrial = $env:TAFL_TRIAL
$oldOrder = $env:TAFL_ORDER

function Write-TaflOverlay([hashtable]$Files) {
    @{Replace=$Files} | ConvertTo-Json -Depth 4 | Set-Content "$work/overlay.json" -Encoding utf8NoBOM
}

function Set-TaflHistory([string]$Kind) {
    $rules = (Get-Content "$src/rules/rules.go" -Raw).Replace("`r`n","`n")
    if ($Kind -eq 'map') {
        # Switch only the repetition structure. Keep the capture reset on
        # both sides and avoid charging the map for cloning during Restore.
        $rules = $rules.Replace('"iter"', "`"iter`"`n`"maps`"").Replace('seen *occurrence','seen map[key]int')
        $rules = $rules.Remove($rules.IndexOf('// Each move shares'),$rules.IndexOf('type key struct')-$rules.IndexOf('// Each move shares'))
        $record = @'
func (g *Game) record(f Frame) {
    if len(f.Captures)>0 || g.seen==nil {g.seen=make(map[key]int)}
    g.Frame=f
    g.seen[f.key()]++
}

// ArticleLookup prepares a single membership check for the test overlay.
func (g Game) ArticleLookup() func() bool {
    k:=g.Frame.key()
    return func() bool {return g.seen[k]>=3}
}

'@
        $rules = $rules.Substring(0,$rules.IndexOf('func (g *Game) record')) + $record + $rules.Substring($rules.IndexOf('// New starts'))
        $rules = $rules.Replace('next.record(f)',"if len(f.Captures)==0 {next.seen=maps.Clone(g.seen)}`nnext.record(f)")
        $rules = $rules.Replace('next.seen.repeated()', 'next.seen[f.key()] >= 3')
        if (!$rules.Contains('maps.Clone(g.seen)')) {throw 'Expected history code missing'}
    } else {
        $rules += @'

// ArticleLookup prepares a single membership check for the test overlay.
func (g Game) ArticleLookup() func() bool {
    return func() bool {return g.seen.repeated()}
}
'@
    }
    $rules | Set-Content "$work/$Kind.go" -Encoding utf8NoBOM
    gofmt -s -w "$work/$Kind.go"
    $files=@{}
    $files["$src/rules/rules.go"]="$work/$Kind.go"
    $files["$src/ai/history_test.go"]="$lab/history_test.go"
    Write-TaflOverlay $files
}

Push-Location "$work/server"
try {
    $env:TAFL_OUT=$out
    $overlay="$work/overlay.json"
    foreach ($trial in @('clocks','longclock','equal','d1','d2','difficulty','d3')) {
        if ('all' -notin $Suite -and $trial -notin $Suite) { continue }
        $env:TAFL_TRIAL=$trial
        $workers=if ($trial -in @('clocks','longclock')) {8} else {4}
        $files=@{}
        $files["$src/ai/matches_test.go"]="$lab/matches_test.go"
        Write-TaflOverlay $files
        go test -count=1 -cpu=$workers -timeout 50m -overlay $overlay -v -run '^TestArticleMatches$' ./games/hnefatafl/ai
    }
    if ('all' -in $Suite -or 'followup' -in $Suite) {
        if (!(Test-Path "$out/d2.csv")) {Copy-Item "$lab/results/d2.csv" "$out/d2.csv"}
        $files=@{}
        foreach($name in @("matches","continue")){$files["$src/ai/${name}_test.go"]="$lab/${name}_test.go"}
        Write-TaflOverlay $files
        go test -count=1 -cpu=4 -timeout 45m -overlay $overlay -run '^TestArticleFollowup$' -v ./games/hnefatafl/ai
    }
    if ('all' -in $Suite -or 'tree' -in $Suite -or 'probe' -in $Suite) {
        $files=@{}
        $files["$src/ai/tree_test.go"]="$lab/tree_test.go"
        Write-TaflOverlay $files
        if ('all' -in $Suite -or 'probe' -in $Suite) {
            go test -count=1 -cpu=1 -overlay $overlay -v -run '^TestArticleClockProbe$' ./games/hnefatafl/ai | Tee-Object "$out/probe.txt"
        }
        if ('all' -in $Suite -or 'tree' -in $Suite) {
            foreach ($mode in @("normal","unordered")) {
                $env:TAFL_ORDER=$mode
                if ($mode -eq 'unordered') {
                    $go=Get-Content -Raw -LiteralPath "$src/ai/choose.go"
                    $unsorted=$go.Replace('s.preferred[ply]); i > 0 {','s.preferred[ply]); i > 0 && false {')
                    if ($unsorted -eq $go) {throw 'Missing ordering rule'}
                    $unsorted | Set-Content -LiteralPath "$work/unsorted.go" -Encoding utf8NoBOM
                    $files["$src/ai/choose.go"]="$work/unsorted.go"
                    Write-TaflOverlay $files
                }
                go test -count=1 -cpu=1 -overlay $overlay -v -run '^TestArticleTree$' ./games/hnefatafl/ai | Tee-Object "$out/$mode.txt"
            }
        }
    }
    if ('all' -in $Suite -or 'recovery' -in $Suite) {
        $files=@{}
        $files["$src/recovery_test.go"]="$lab/recovery_test.go"
        Write-TaflOverlay $files
        go test -count=3 -timeout 4m -overlay $overlay -v -run '^Test(ArticleRedelivery|RoomRecoveryAtEveryCut|ComputerRecoveryAndRematch)$' ./games/hnefatafl | Tee-Object "$out/recovery.txt"
    }
    if ('all' -in $Suite -or 'history' -in $Suite) {
        foreach ($kind in @('list','map')) {
            Set-TaflHistory $kind
            go test -count=1 -overlay $overlay ./games/hnefatafl/rules ./games/hnefatafl/ai
            go test -c -overlay $overlay -o "$work/$kind.exe" ./games/hnefatafl/ai
        }
        for ($i=0; $i -lt 7; $i++) {
            $order=if ($i%2 -eq 0) {@('list','map')} else {@('map','list')}
            foreach ($kind in $order) {
                & "$work/$kind.exe" '-test.cpu=1' '-test.run=^$' '-test.bench=^BenchmarkArticle$' '-test.benchtime=300ms' '-test.benchmem' | Tee-Object -Append "$out/$kind.txt"
            }
        }
    }
    if ('all' -in $Suite -or 'check' -in $Suite) {
        if ('all' -notin $Suite) {$env:TAFL_OUT="$lab/results"}
        $files=@{}
        foreach ($name in @('matches','continue','check')) {$files["$src/ai/${name}_test.go"]="$lab/${name}_test.go"}
        Write-TaflOverlay $files
        go test -count=1 -overlay $overlay -v -run '^TestArticle(Archive|Example)$' ./games/hnefatafl/ai
    }
} finally {
    $env:TAFL_OUT=$oldOut
    $env:TAFL_TRIAL=$oldTrial
    $env:TAFL_ORDER=$oldOrder
    Pop-Location
}
