# Changelog

## v0.4.0

Command failures now reach MCP clients as real errors, and the sandbox shell
finally shows stderr.

### Features

- **MCP exec failure reporting**: a command that exits non-zero returns a tool
  error (`isError: true`) whose text carries the merged stdout/stderr and an
  `[exit code N]` trailer, so `cat` on a missing file lands in the client as an
  error instead of a silent success
- **REST exec**: `ExecResponse` gains an `exit_code` field
- **gRPC exec**: `ExecResponse.error` is now populated on non-zero command
  exits
- **DNS rebinding guard**: optional `STEADARY_SERVER_ALLOWED_HOSTS`
  (comma-separated Host-header allowlist) protects the MCP Streamable HTTP
  transport; loopback Hosts always pass. Unset by default, which keeps the
  previous behavior

### Fixed

- **stderr visibility**: the session shell previously diverted all stderr of
  `bwrap`, `bash`, and every child into an internal buffer that nobody read.
  stderr is now wired to the PTY, so error output is visible in the WebSocket
  terminal and in `exec` results. Startup diagnostics for immediately-exited
  shells are drained from the PTY master instead

### Changed

- **Dependencies**: `mcp-go` bumped `v1.5.0` → `v1.10.0`, picking up
  Streamable HTTP server hardening from v1.6–v1.10
- **Build**: dist builds are reproducible (`-trimpath`) and consistently
  stripped (`-s -w`)
- **Exec completion marker**: now carries the exit code (`marker <n>`);
  markers without a numeric exit code no longer complete an exec

### Upgrade Notes

- MCP clients that assumed every `exec` result is a success text must handle
  `isError: true` for failed commands (the result content format is otherwise
  unchanged)
- Deployments still setting `STRATA_*` variables (e.g. containers created
  before the v0.3.0 rename) must move to `STEADARY_*`; this release does not
  add compatibility aliases

### Notes

- Verified with unit tests under `-race` (including a real PTY bash suite),
  and end-to-end MCP suites in both protocol modes on Linux/bwrap hosts

## v0.3.0

Renamed the project from Strata to Steadary across its source, runtime, build, deployment, and documentation identity, while leaving every API contract unchanged.

### Changed

- **Rename**: the project is now Steadary. The CLI command, the `STEADARY_*` environment variable prefix, the default session root (`/tmp/steadary/sessions`), build artifacts, container images, container names, and volume names all use the new identity
- **Hard break**: the old `strata` executable and the `STRATA_*` environment variables are no longer recognized; there are no compatibility aliases
- **Go module**: the module path is now `github.com/liut/steadary`

### Compatibility

- The REST API is unchanged: same routes, request and response fields, status codes, and `owner_id` / `session_id` / `X-Owner-Id` / `X-Session-Id` identity semantics
- The WebSocket API is unchanged, including its message shapes
- The gRPC API is unchanged: the package, service, and methods remain `sandbox.SandboxService` with the same five methods
- The MCP API is unchanged: the endpoint remains `/mcp/`, and the core tools remain `exec`, `read`, `write`, and `edit` with unchanged argument names. Only the server display name changed
- The StdIO wrapper keeps its `strata_exec` and `strata_stats` tool identifiers, which are part of that wrapper's own MCP contract

### Upgrade Notes

- **Silent fallback**: obsolete `STRATA_*` environment variables are ignored without error, so an upgraded deployment that still sets them falls back to the Steadary defaults — for example `STRATA_SERVER_ADDR` now resolves to `:2280`. Rename them before upgrading
- The old `strata` command no longer exists; use `steadary`
- The default listen port remains `2280`

### Notes

- Existing session directories and named volumes are not migrated; treat them as disposable runtime state and roll over with explicit configuration
- Added contract tests that pin the REST route methods, the WebSocket message shapes, the gRPC service descriptor and full method names, and the MCP tool inventory independently of the server display name

## v0.2.0

Expanded the MCP file workflow and protocol support, and added an Apple Container deployment path.

### Features

- **MCP file tools**: added `read`, `write`, and `edit` for persistent sandbox files under `/root`, with workspace containment, UTF-8 validation, atomic writes, path locking, exact-match validation, and diff/patch results
- **MCP 2026-07-28**: upgraded `mcp-go` from `v0.45.0` to `v1.5.0` and enabled stateless Streamable HTTP requests without `initialize` or an MCP transport session
- **Legacy compatibility**: retained initialize-based MCP `2025-11-25` support, including transport sessions
- **Apple Container**: added an arm64 runtime image and documentation for running Strata on Apple silicon

### Upgrade Notes

- Building now requires Go 1.25.5 or newer
- Strata sandbox identity remains explicit through `owner_id` / `session_id` or `X-Owner-Id` / `X-Session-Id`; `X-Session-Id` is unrelated to the removed `Mcp-Session-Id` transport header
- Modern MCP requests carry their own protocol metadata; responses include `resultType`, server identity, and cache hints. Legacy responses retain the initialize/session contract

### Notes

- Added protocol-level HTTP coverage for discovery, tool listing, header and version validation, removed transport behaviors, and modern/legacy interoperability
- The MCP smoke test now defaults to the modern flow; set `STRATA_MCP_LEGACY=1` to exercise legacy compatibility
- Added `make test` for the packages under `pkg/` that contain tests

## v0.1.0

Kernel overlay driver overhaul: mounts now persist for the session lifetime with automatic fallback, and shell exec timeout is configurable.

### Features

- **Kernel overlay overhaul**: mounts persist for the whole session — direct mount with `CAP_SYS_ADMIN`, or in the same user+mount namespace as bwrap for unprivileged/rootless; automatic fallback to tmpfs on mount failure
- **Configurable exec timeout**: `STRATA_SERVER_SHELL_TIMEOUT` (default `30s`) for HTTP / MCP / gRPC exec
- **Rootfs auto-detection**: host system dirs are bound only for the minimal rootfs; a complete rootfs gets full isolation

### Notes

- `py3-uv` added to the runtime Docker image; kernel overlay demo documented in `docs/kernel-overlay-demo.md`
- Linux-only test fixes and errcheck / formatting cleanup

## v0.0.1 (initial)

Initial release of Strata — a lightweight session sandbox providing isolated shell environments via Linux namespaces and overlayfs.

### Features

- **Isolation**: Linux namespace + bubblewrap + fuse-overlayfs per session
- **Multi-protocol API**: HTTP REST, WebSocket, gRPC, MCP
- **Overlay persistence**: writable upper layer with shared lower base; changes do not affect host
- **TTL cleanup**: automatic session expiry
- **Flexible identity**: path-based or header-based (`X-Owner-Id`, `X-Session-Id`)
- **Configurable**: envconfig-driven (`STRATA_*`); overlay driver switchable (`fuse` / `kernel` / `none`)

### Notes

- Requires Linux kernel ≥ 5.11
- Runtime deps: `bubblewrap` (bwrap), `fuse-overlayfs`
- Build dep: Go ≥ 1.25, `meson`, `libcap-dev`
- bwrap needs access to Linux namespaces; do not apply file capabilities to modern bwrap.
  Containers must grant `CAP_SYS_ADMIN` when bwrap runs inside them.
