# AGENTS.md - Guidelines for Agentic Coding

## Standard production release

1. Commit the intended code, tests and documentation. Keep local credentials, build output and chat attachments out of Git.
2. Merge the work into the repository's mainline, currently `master` on `origin`. Preserve unrelated work in other checkouts.
3. Test the merged commit and build the production image from a clean export of that commit. Check the latest Git tags and Fly release number.
4. Create an annotated `v<number>` tag on the merge commit matching the next production release. Include the immutable image digest in the tag message. Push the mainline and tag together.
5. Deploy that exact image to `jst-dev` with `fly.toml`. Verify the remote tag, running image, health checks and affected pages on `https://jst.dev`.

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
