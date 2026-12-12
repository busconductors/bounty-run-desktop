<div align="center">

# Bounty Runner · Desktop

**The recon-to-report engine, in a window.** Point it at a target, pick how deep
to go, and watch findings stream in — no terminal required.

![release](https://img.shields.io/badge/release-v1.2.0-f85149)
![platform](https://img.shields.io/badge/Linux%20amd64%20·%20arm64%20|%20Windows%20x64-30363d)
![engine](https://img.shields.io/badge/engine-v1.9.1-3fb950)
![license](https://img.shields.io/badge/license-proprietary-30363d)

![Bounty Runner Desktop — live run](docs/screenshot.png)

</div>

## ⚡ Install

Grab the latest build from the **[Releases page](https://github.com/busconductors/bounty-run-desktop/releases/latest)**
and pick the file that matches your machine — Linux `amd64` for most
laptops/servers, Linux `arm64` for Apple-silicon VMs, Raspberry Pi, and arm64
Linux, or the Windows x64 installer. The engine is
bundled inside the app, so there's nothing else to install.

**Option A — `.deb` (Debian / Ubuntu / Kali)** — installs a **Bounty Runner**
entry in your app menu:

```bash
sudo apt install ./bounty-runner-1.2.0-linux-amd64.deb
```

Then launch **Bounty Runner** from your menu, or run `bounty-runner`.

**Option B — `.AppImage`** — download, mark executable, run:

```bash
chmod +x bounty-runner-1.2.0-linux-arm64.AppImage
./bounty-runner-1.2.0-linux-arm64.AppImage
```

> Needs `libfuse2` on some distros (`sudo apt install libfuse2`), or run it with
> `--appimage-extract-and-run`. Binaries are **unsigned** — your OS may warn on
> first launch.

**Option C — Windows x64 installer (experimental)** — run
`bounty-runner-1.2.0-windows-amd64-installer.exe`. It installs per user (no
administrator rights) under `%LOCALAPPDATA%\Programs\Bounty Runner`.

> The installer is **unsigned**, so Windows SmartScreen will warn on first run
> ("Windows protected your PC" → *More info* → *Run anyway*). The app needs the
> Microsoft **WebView2 runtime**; the installer checks for it and, if it is
> missing, runs Microsoft's bootstrapper, which downloads it (this needs an
> internet connection). The scanning tools the engine drives are installed from
> the app's **Doctor** screen, using winget.

## What it is

Bounty Runner Desktop is a native app (Wails: Go + web UI) wrapping the Bounty
Runner engine — the same **recon → scan → report → track** pipeline you'd drive
from the CLI, with the engine frozen and bundled inside. One window gives you:

- **Stages rail** — passive, active, and intrusive stages with live timing and per-stage counts.
- **Findings table** — severity-sorted (CRIT / HIGH / MED / LOW / INFO), filterable, searchable.
- **Inspector** — request / response / meta for the finding you select.
- **Live log** — raw tool output (subfinder, httpx, nuclei, …) as the run happens.

## ⚠️ Authorized use only

Bounty Runner runs **active, sometimes intrusive, scans**. Only point it at
assets you own or are **explicitly authorized** to test — a published bug-bounty
scope or a signed engagement. Staying in scope is your responsibility.

## Using it

1. Launch **Bounty Runner** from your menu (or run `bounty-runner`).
2. Enter a **target** — a domain, an IP, or a **CIDR** range.
3. Pick a **preset** (how deep the run goes) and start it.
4. Watch stages advance and findings stream into the table; click any finding to inspect it.
5. When the run finishes, open the generated **`FINDINGS.md`** / **`summary.html`** straight from the app.

## AI features (optional, off by default)

The app can use a language model to help with the write-up. Nothing is sent
until you turn it on in **Settings** and allow it for the specific run.

**Features**

- **Executive summary** for the report, in a tone you choose.
- **Failure explainer** — why a stage failed or came up empty.
- **Submission draft** for one finding (CVE ids the scanner did not name are
  dropped, CVSS vectors are validated), exportable as Markdown.
- **Triage** — a priority and false-positive score per finding or cluster. It
  only writes suggestions beside the run; no finding is changed or hidden.
- **Policy to scope** — paste a program policy and get a proposed launch scope,
  shown as a diff you accept or discard.
- **Narrative gap-fill** — impact and remediation text for templates the report
  has no text for.
- **Retest letter** from a diff of two runs.

**Providers** — Venice (the default), Anthropic, OpenAI or another
OpenAI-compatible endpoint, or a local Ollama (`localhost:11434`). You pick the
models and a per-run token cap in Settings.

**API keys** are stored in the operating system keyring — Secret Service on
Linux, Credential Manager on Windows — not in the settings file or a run
directory. For Anthropic only, the `ANTHROPIC_API_KEY` environment variable is
used as a fallback when no key is stored.

**What leaves your machine.** Requests go to the provider endpoint you
configured and nowhere else. Scan content is wrapped as untrusted data in each
prompt and capped in size. By feature:

- *Summary:* the target, counts (subdomains, live hosts, origin candidates,
  content paths, findings by severity), skipped stages, run duration, the
  report's cover fields (client, engagement, prepared by, team), and each
  finding's severity, template, name, host and URL without its query, plus
  clusters that share a root cause.
- *Failure explainer:* stage results and warning or error log lines, with
  credentials, URL query strings and your home directory removed.
- *Submission draft:* the finding's metadata, what its scanner template says
  about it, and its tracker record. Without bodies the URL loses its query and
  the reproduction is reduced to the method and bare URL.
- *Triage:* finding and cluster metadata, and tracker history (status, title,
  URL, notes) of earlier duplicate or not-applicable findings on the same
  templates. Full URLs and evidence go only when bodies are allowed.
- *Policy to scope:* the policy text you paste. Nothing is written to disk.
- *Narrative gap-fill:* only template ids and their scanner info blocks, with
  any CVE ids the scanner named.
- *Retest letter:* both targets and the diff between the two runs, with URL
  queries removed. Never evidence.

Request and response **bodies** (matched evidence, the full request and
response, and the full reproduction command) are additionally off unless you
enable sending bodies in Settings, and are never sent for a run whose evidence
was kept unredacted. Even without bodies, target names and finding metadata
leave your machine when you use a hosted provider, so enable AI only for
engagements where that is permitted, or point it at a local Ollama. Results are
stored in the run's `ai/` folder.

---

<details>
<summary><b>Build from source</b></summary>

The desktop is self-contained: the engine and `core` are vendored at
`third_party/bounty-run/`, so building needs nothing from the public `bounty-run`
repo and makes no network calls to it.

Requires Go, Node, Python 3, [Task](https://taskfile.dev), `wails3`, and the
GTK4 / WebKitGTK dev libraries.

```bash
task engine:build   # freeze the vendored engine into .engine/ (PyInstaller)
task package        # build bin/*.AppImage and bin/*.deb against that engine
```

**Native architecture only.** PyInstaller can't cross-compile, so build on the
architecture you ship — an arm64 box produces arm64 artifacts; an amd64 release
needs a native amd64 build.

</details>

<details>
<summary><b>Update the vendored engine</b></summary>

The engine + `core` tree was added with `git subtree`.

- Upstream: https://github.com/busconductors/bounty-run
- Currently vendored: **v1.9.1**

To pull a new upstream release:

```bash
task engine:sync TAG=vX.Y.Z
```

This runs `git subtree pull --prefix third_party/bounty-run … TAG --squash`; the
squash commit records the upstream tag. `TAG` is required. Update the "currently
vendored" line above when you sync.

</details>

<details>
<summary><b>Versioning &amp; releases</b></summary>

`VERSION` (currently `1.2.0`) is the single source of truth — stamped into the Go
binary (via ldflags), the `.deb`, and the `.desktop` entry. It is the desktop's
own version, independent of the engine's.

To cut a release: bump `VERSION`, then run the **Release** workflow
(Actions → Release). It builds Linux `amd64` + `arm64` and Windows x64, then publishes a
`desktop-v<version>` release with the `.deb` / `.AppImage` for both arches, the Windows x64 installer and a
`SHA256SUMS`. The release notes come from the matching `CHANGELOG.md` section,
which must exist.

</details>

## License

Proprietary — see [LICENSE](LICENSE).

---

<div align="center"><sub>Authorized testing only.</sub></div>
