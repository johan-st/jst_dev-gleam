# AGENTS.md - Guidelines for Agentic Coding

## Standard production release

**Use `fly deploy --build-only --push --remote-only --depot=false` from the runtime image directory.** The default Depot builder returned `401 Unauthorized` during the v87 registry push. The v86/v87 process compiles locally, packages the binaries on Fly, then deploys by digest. Skip bare `fly deploy` and `make deploy` for production.

Run the blocks in order in one fresh PowerShell 7.4+ session from the repository root. Stop on failure. Use the installed Fly CLI, Git, Gleam/Erlang, Node/npm, Chrome and Go with access to the private Scion module.

### 1. Select the release and export the commit

Commit the intended code, tests and docs. Merge onto `master`, preserving unrelated work in other checkouts. Keep credentials, chat attachments and build output out of Git. Check the latest Git tags and Fly release. The next tag must match the next Fly release number.

```powershell
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$repo = $PWD.Path
git fetch origin master --tags
git tag --sort=-version:refname --list 'v*' | Select-Object -First 5
$revision = git rev-parse master
git merge-base --is-ancestor origin/master $revision
$current = @(fly releases -a jst-dev --image)[1]
$current
if ($current -notmatch '^v(\d+)\s+complete\s') { throw 'Check latest Fly release' }
$tag = 'v' + (1 + [int]$Matches[1])
if (git tag --list $tag) { throw "$tag already exists" }
$label = "$tag-$(git rev-parse --short $revision)"
$work = (New-Item -ItemType Directory -Path "build/$label-$(Get-Random)").FullName
$site = (New-Item -ItemType Directory -Path "$work/site").FullName
$imageDir = (New-Item -ItemType Directory -Path "$work/image").FullName
git archive --format=tar --output="$work/release.tar" $revision
tar -xf "$work/release.tar" -C $site
```

### 2. Test and build locally

Use the exported sources. For a warm build, only reuse matching `jst_lustre/build/packages` and `jst_lustre/build/.lustre/bin` caches. Confirm explicit passes for all three Chrome suites. Missing E2E variables silently skip them.

```powershell
Set-Location "$site/jst_lustre"
gleam test
gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css --outdir=../compiled
Copy-Item ../compiled/jst_lustre.min.css,../compiled/jst_lustre.min.mjs ../server/web/static/
npm install --prefix build/browser-check --ignore-scripts playwright-core@1.66.1
$env:NODE_PATH = (Resolve-Path build/browser-check/node_modules).Path
Set-Location "$site/server"
go test -count=1 ./...
go vet ./games/... ./web
$env:JST_GAME_E2E = "$site/compiled"
$env:JST_CHAT_E2E = $env:JST_GAME_E2E
go test -count=1 -timeout 4m -v ./web -run '^Test(Game|Chat|Thread)Browser$'

$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
go build -mod=readonly -trimpath '-ldflags=-s -w' -o "$imageDir/phos" github.com/johan-st/phos/cmd/phos
go build -mod=readonly -trimpath '-ldflags=-s -w' -o "$imageDir/run-app" .
Copy-Item "$site/fly.toml" "$imageDir/fly.toml"
Set-Location $imageDir
@"
FROM gcr.io/distroless/base-debian12
LABEL org.opencontainers.image.revision="$revision" org.opencontainers.image.version="$tag"
ENV JST_DEPLOY_VERSION="$tag"
COPY --chmod=755 run-app phos /usr/local/bin/
ENTRYPOINT ["run-app"]
"@ | Set-Content Dockerfile -Encoding utf8NoBOM
```

### 3. Push the image, tag and deploy

The image directory should contain only `Dockerfile`, `fly.toml`, `run-app` and `phos`. Capture the registry's final `digest: sha256:…` line. The earlier `writing image sha256:…` line is a local image ID. Recheck production before tagging. Never move a published tag or force-push.

```powershell
fly deploy -a jst-dev --config fly.toml --build-only --push --image-label $label --remote-only --depot=false 2>&1 | Tee-Object "$work/push.log"
if ((Get-Content "$work/push.log" -Raw) -notmatch "${label}: digest:\s+(sha256:[0-9a-f]{64})\b") { throw 'Missing registry digest' }
$image = "registry.fly.io/jst-dev@$($Matches[1])"
Set-Location $repo
if (@(fly releases -a jst-dev --image)[1].Split()[0] -ne $current.Split()[0]) { throw 'Fly release changed' }
if ((git rev-parse master) -ne $revision) { throw 'Local master changed' }
git tag -a $tag $revision -m "jst.dev production $tag" -m $image
git push --atomic origin refs/heads/master:refs/heads/master "refs/tags/${tag}:refs/tags/$tag"
$refs = git ls-remote origin refs/heads/master "refs/tags/$tag" "refs/tags/$tag^{}"
if ("$revision`trefs/heads/master" -notin $refs -or "$revision`trefs/tags/$tag^{}" -notin $refs) { throw 'Remote revision mismatch' }
```

Once remote `master` and the annotated tag both point to `$revision`, deploy the image recorded in the tag.

```powershell
if ((git cat-file -p $tag | Select-Object -Last 1).Trim() -ne $image) { throw 'Tag digest mismatch' }
fly deploy -a jst-dev --config "$imageDir/fly.toml" --image $image --strategy rolling --wait-timeout 4m
fly releases -a jst-dev --image | Select-Object -First 2
fly machines list -a jst-dev --json | ConvertFrom-Json | ForEach-Object {
  "$($_.id) $($_.state) v$($_.config.metadata.fly_release_version) $($_.image_ref.digest) $($_.checks.status)"
}
fly checks list -a jst-dev
```

Confirm the release is complete, every machine has the tagged version and digest, and running machines pass HTTP checks. Fly may auto-stop idle machines. Verify affected routes and behavior on [jst.dev](https://jst.dev), including a live interaction and refresh. Compare served `/static/jst_lustre.min.{mjs,css}` with `$site/compiled` for frontend changes.

## Build/Test Commands
- **Go Server**:
  - Build: `go build ./server`
  - Run tests: `go test ./server/...`
  - Run single test: `go test ./server/path/to/package -run TestName`
  - Benchmark: `go test -bench=. ./server/path/to/package`
  - Lint: `cd server && golangci-lint run`
  - Check: ``

- **Gleam Frontend**:
  - Check code: `gleam check`
  - Run tests: `gleam test`
  - Run single test: `gleam test -m test_name_test`

## Code Style Guidelines

### Frontend
- Serve the same SPA shell for every page URL, including direct links and refreshes, regardless of session. Render sign-in, permission and error states in Lustre. Protect data, streams and writes at the server boundary. Test signed-out deep links and sign-in on the requested route.
- Keep internal navigation in the existing Lustre model and Modem router. Transition on primary mouse-down, preserve keyboard and modified link behavior, and add one history entry per transition. Reuse loaded data across tabs. Check that warm switches cause no document reload, network request, or loading placeholder. Clear private data on logout or scope changes and verify protected operations on the server.
- Keep all interactive state in the Lustre model. Bind inputs, selections, checkboxes and expanded panels to model values and messages. Read current values in update on submit. Test unrelated clock and live updates, rapid input followed by submit, and clearing private state on navigation or sign-out.
- Treat the UI screen at `/ui-components` as the component catalog and visual standard for every jst.dev screen, including admin, invitations, dialogs and error states.
- Build views with the shared Gleam/Lustre components in `jst_lustre/src/view/ui.gleam`. Check the catalog before starting. Keep page code focused on data, behavior and layout.
- If an existing component falls short, fix or extend it in place. If a control is missing, add it to the shared module. Show the real component and its relevant states in `view_ui_components` in `jst_lustre/src/jst_lustre.gleam` in the same change.
- Always preserve the existing typography, colors, spacing, borders, interaction states and responsive behavior. Avoid page-specific copies, CSS overrides and separate HTML implementations of controls.
- Test shared changes with `gleam test`. Check the UI screen and affected pages at narrow and wide widths, including keyboard interaction.

### Go
- Use error handling with explicit returns (`if err != nil { return err }`)
- Follow standard Go naming: CamelCase for exported, camelCase for private
- Group imports: standard lib, then third-party, then local packages
- Use context for cancellation and timeouts
- Format code with `gofmt -s` and `goimports -local jst_dev/server`
- Avoid unnecessary whitespace (leading/trailing newlines)
- Use nats for inter service communication (if possible)
- Use `package/api` for defining interactions from other go code within the server.

### Gleam
- Use snake_case for function and variable names
- Use PascalCase for type names and constructors
- Pattern matching for error handling
- Explicit type annotations for public functions
- Organize imports alphabetically
- Use `case` for pattern matching
  - Case expressions look like this:
    ```gleam
    case expression {
      pattern -> {
        expression
      }
      pattern -> {
        expression
      }
    }
    ```
- Grouping code in gleam looks like this:
```gleam
  let i = 0 + {3 * 2}
```

### General
- Document public APIs with comments
- Keep functions small and focused
- Use descriptive variable names
