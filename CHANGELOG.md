# Changelog

All notable changes to Bounty Runner Desktop are recorded here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). This is the
desktop's own version, independent of the engine it vendors; each entry names
the engine version it ships with.

## [1.2.0] - Unreleased

Bundled engine: 1.9.1.

### Added
- Windows x64 installer (experimental, unsigned): a per-user NSIS installer that
  installs the WebView2 runtime when it is missing.
- Windows support across the app: engine discovery for `bounty-run.exe`, the
  outputs root under `LOCALAPPDATA`, case-insensitive PATH matching, a hidden
  engine console window, a named window class, and PDF export through WebView2.
- Doctor installs missing tools on Windows with winget (agreements accepted, the
  reason for a failed install shown), offers to install Go when a Go tool needs
  it, and shows tools Windows cannot have as unavailable rather than missing.
- CI runs the Go tests on `windows-2025` as well as Linux.

### Changed
- The vendored engine moves from 1.6.1 to 1.9.1.
- The Linux build tasks are limited to Linux, and the Taskfile no longer relies
  on shell-isms so the same tasks work on Windows.
- When the engine is not found, the error says where it belongs.

### Fixed
- Triage batches are sized to fit the model's output allowance.
- A reply that is not valid JSON now loses only its own call, not the whole
  batch.
- The keyring implementation (`internal/secrets`) was missing from version
  control because an ignore rule swallowed it; it is committed.
- Doctor adds the folder a Windows install landed in to the tool directories.
- Tests use platform path separators and PATH list separators, and the Unix-only
  tests are skipped on Windows.

## [1.1.0] - 2026-12-10

Bundled engine: 1.6.1 (CIDR seeding and the opt-in `--noauth` stage).

### Added
- Settings screen with a persisted store: launch defaults that pre-fill the
  Launch form, tool directories prepended to PATH for runs and Doctor, default
  table density and PDF theme, and a data panel with the read-only outputs root
  and a one-shot IP-intel refresh.
- Light and dark app themes: follows the system theme, previews live before
  saving, and matches the native window background.
- Optional AI assistance, off until enabled in Settings and allowed per run,
  with the provider API key kept in the OS keyring:
  - executive summary drafting for the report;
  - a failure explainer for stages that failed or came up empty;
  - submission drafting with CVE and CVSS validation, exported as Markdown;
  - two-pass triage with a priority badge, false-positive scoring and an accept
    flow;
  - program policy to scan-scope extraction, previewed as a diff before it is
    applied;
  - narrative gap-fill for the impact and remediation text a report lacks;
  - retest letter drafting from a two-run diff.
  Providers: Venice (default), Anthropic, OpenAI-compatible endpoints and Ollama.
  A per-run token budget caps usage. Scan content is wrapped as untrusted data
  in every request.
- Two-run diff view.
- Launch the engine's IP and CIDR range scans from the Launch screen.
- Desktop wrapper over the engine's tracker, and request-patch validation.
- Regenerate the engine report from a run directory.

### Changed
- README rewritten as a user-facing install-and-run guide.

### Fixed
- Narrative gap-fill refuses runs whose report cannot be rebuilt.
- The draft drawer closes when the selection changes.
- The pre-paint theme is kept until settings have loaded.

## [1.0.0] - 2026-11-26

First release. Bundled engine: 1.4.0.

### Added
- Native desktop app (Wails v3: Go and a Svelte frontend) around the Bounty
  Runner engine, which is vendored and frozen inside the app.
- Launch screen with validated options, engagement identity capture, and a rate
  limit bound.
- Live Monitor: stages rail, severity-sorted findings table, request, response
  and meta inspector, raw tool log, and status bar with run controls.
- Run history and findings views.
- Sandboxed report viewer, and export of the report to a light or dark PDF.
- Doctor: toolchain check with install actions and a soft gate.
- Linux packages for amd64 and arm64: `.deb` and `.AppImage`.
- Standalone build: the engine and `core` are vendored with `git subtree`, built
  into a PyInstaller sidecar, with a one-command upstream sync.
- Manual release workflow that builds both architectures and publishes
  checksums.

### Fixed
- Frameless window drag on ARM64 WebKitGTK.
- Report summary counts reconcile with the finding cards, and recon coverage is
  shown.
- Report frame navigation is blocked and format characters are stripped.
