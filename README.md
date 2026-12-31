# v2pingo

**English** · [فارسی](README.fa.md)

A fast, lightweight and robust CLI tool that tests V2Ray-compatible proxy configurations
extracted from subscriptions, using the **sing-box core in-process**.

Written in Go, it tests every configuration directly in memory — without binding any local
TCP listening port — and measures the true end-to-end HTTP round-trip latency with strict
concurrency and timeout controls.

---

## Table of contents

- [Features](#features)
- [Requirements](#requirements)
- [Installation & Build](#installation--build)
  - [Releases (prebuilt binaries)](#releases-prebuilt-binaries)
  - [Windows](#windows)
  - [Linux](#linux)
  - [macOS](#macos)
  - [Cross-compiling (build for any OS)](#cross-compiling-build-for-any-os)
  - [Build from source (any OS)](#build-from-source-any-os)
- [Quick Start & Usage](#quick-start--usage)
- [How a test works (two-phase)](#how-a-test-works-two-phase)
- [Subscription List File (`sub-input.txt`)](#subscription-list-file-sub-inputtxt)
- [Subscription Cache (`cache/`)](#subscription-cache-cache)
- [CLI Options](#cli-options)
- [Workers & Timeout](#workers--timeout)
- [Terminal UI (TUI)](#terminal-ui-tui)
- [Batch Size, Batched Runs & Resume](#batch-size-batched-runs--resume)
- [Output Examples](#output-examples)
- [Running Tests](#running-tests)
- [Architecture Overview](#architecture-overview)
- [Privacy & Security Notes](#privacy--security-notes)
- [Contributing](#contributing)
- [Disclaimer](#disclaimer)
- [License](#license)

---

## Features

- **In-process sing-box core:** direct in-memory dialing (`DialContext`) with **zero local
  proxy listening ports** (`127.0.0.1:XXXX`), so there is no local port exhaustion and no
  firewall interference.
- **Two-phase testing with quality metrics:** a cheap raw **TCP precheck** (with one short retry
  for flaky paths) eliminates dead nodes first; reachable nodes then run **multiple HTTP probes**
  (default 3) to measure success rate, p50/p95/min/max latency (time to the response headers,
  i.e. TTFB) and jitter. The default target is the redirect-free 204 endpoint
  `https://cp.cloudflare.com/generate_204`, so the ping is not inflated by a redirect or by page
  download. A node counts as healthy
  only when at least one probe returns HTTP **2xx** *and* its success rate meets the threshold
  (default 50%, i.e. a majority: 2 of 3 probes). Flaky nodes are reported separately and are never saved.
  The first probe gets the full first-probe budget; if it succeeds the remaining probes run in
  parallel, otherwise each retry is capped at 4s and the test stops once the outcome can no longer
  change (for example after two failures at the default threshold). The running TUI also shows
  each probe live as it finishes.
- **Optional post-run speed test:** after the health results are reported and saved, an optional
  second pass can measure download and upload throughput on the saved healthy links, so it never
  delays the health results. You choose both payload sizes. When the target is a Cloudflare URL
  the Cloudflare speed endpoints are selected automatically with the chosen download size;
  `-speed-down-url` / `-speed-up-url` override them for other targets, and `-speed=false`
  disables the offer. This exposes upload bottlenecks that a single GET hides.
- **Sanitized detailed report:** every run writes a sidecar `results_*.md.details.md` table with
  per-node quality, probe counts, p50/p95/min/max latency, TTFB, jitter, HTTP status and failure
  reason — without any credentials or share links. The post-run speed test writes its own
  sanitized report.
- **Multiple protocol support:**
  - **VLESS:** TCP, WebSocket, gRPC, TLS, Reality (`pbk`, `sid`, `fp`), and Vision flow
    (`xtls-rprx-vision`).
  - **VMess:** standard v2rayN JSON format, TCP, WebSocket, gRPC and TLS.
  - **Trojan:** TLS, WebSocket and gRPC transports.
  - **Shadowsocks:** standard SIP002 (plain / base64 userinfo) and legacy base64 URI formats.
  - **SOCKS:** `socks://` and `socks5://` links with plain, base64 and legacy
    fully-encoded userinfo. Bare `ip:port` entries (no scheme, IPv4 or bracketed
    IPv6) carry no protocol information and are treated as unauthenticated
    SOCKS5 proxies; they are written back to the results file in the canonical
    `socks5://ip:port` form.
  - **Hysteria2:** `hysteria2://` and `hy2://` links with URI parameters (`sni`, `insecure`,
    `obfs`/`obfs-password`, `pinSHA256`, `up`/`down`) and port hopping (`mport`, multi-port
    authority).
  - **WireGuard:** `wireguard://` and `wg://` links (private key, `publickey`, `presharedkey`,
    `address`, `mtu`, `reserved`). WireGuard is tested through a sing-box **endpoint**, the
    only form sing-box still supports since the legacy outbound was removed.
- **Flexible subscription handling:**
  - Subscription URLs are read from [`sub-input.txt`](sub-input.txt) in the project root, one
    URL per line, so the list can be edited without rebuilding.
  - Every source is cached in [`cache/`](#subscription-cache-cache); before a run starts you
    are asked whether to refresh the files from the network or reuse the copies downloaded
    earlier.
  - Automatically rewrites GitHub `/blob/` URLs to `raw.githubusercontent.com`.
  - Decodes raw plain-text links, single/multiline Base64 (standard and URL-safe, padded and
    unpadded) and mixed subscription payloads.
  - Normalizes and deduplicates configurations (ignoring remark `#fragments` for uniqueness).
  - Resilient fetching: a failed source emits a warning without aborting the run, and a failed
    refresh keeps the cached copy of that source.
- **Controlled concurrency & timeouts:**
  - Fixed worker pool (default: `200` concurrent workers).
  - Strict per-config context timeouts (default: `30s`) covering the handshake, connection setup
    and all health probes of that config. The first probe gets its share of the budget, later
    probes are capped at `4s`, and probing stops early when the outcome is already decided. Speed
    tests use their own `-speed-timeout` (default `8s`).
  - Safe resource cleanup (`defer` for box instances, transports, idle connections and HTTP
    bodies).
- **Clean, sanitized output:**
  - Real-time live status updates that never leak credentials, passwords, UUIDs or Reality keys.
  - Optional verbose mode (`-v` / `-verbose`) for inspecting failures.
  - Graceful shutdown on `Ctrl+C` (`SIGINT` / `SIGTERM`) that halts workers safely and prints a
    summary for completed tests.
- **No elevated privileges required:** the tool only builds outbound dialers — it never creates
  a TUN interface or touches system routing — so it runs as a normal user with no admin/root.
- **Re-importable results:** saved entries are the original share links, so the results file can
  be fed straight back into a v2rayN / sing-box client.
- **Hardened fetching:** subscription downloads send a `v2rayN/6.0` User-Agent, which avoids some
  host-based blocks.
- **Bounded response read:** each health probe reads only the first ~4 KB of the response body, so
  the reported latency reflects the handshake plus time-to-first-bytes rather than a full page
  download; the speed test reads its own bounded payload separately.
- **Opt-in shareable results:**
  - Once the results file is written, the tool asks whether to upload it to a paste
    service (paste.rs by default) — answering `y` / `yes` uploads it and prints the link,
    any other answer simply keeps the local file.
  - Automatic fallback: if paste.rs fails (HTTP error, timeout, DNS/TLS or any connectivity
    problem), the same file is tried against [paste.c-net.org](https://paste.c-net.org/) and
    then [dpaste.org](https://dpaste.org/), and the first successful link is printed.
  - The question is asked only when a results file with healthy configurations actually exists;
    empty runs save nothing and are never asked about.
  - If the upload fails, the error is reported and you are asked whether to retry.
  - Skip the question entirely with `-paste=false`, or point it at another paste service with
    `-paste-url` (a custom endpoint is used alone, without the built-in fallbacks).
  - The TUI shows the same questions on its done screen.
- **Opt-in post-run speed test:**
  - After the results are saved and the paste decision is finished (uploaded, skipped, disabled,
    or given up after a failed retry), the tool asks whether to run a download/upload speed test
    on the saved healthy links. Declining (or non-interactive EOF) leaves the run unchanged.
  - Answering yes asks for a download size and an upload size using free-form byte values or
    `B`/`KB`/`KiB`/`MB`/`MiB` suffixes (powers of 1024). Defaults are `1MB` down and `256KB` up;
    the maximums are `64MB` down and `16MB` up (`-speed-down-bytes` / `-speed-up-bytes` change
    the defaults). Invalid answers are re-prompted and EOF aborts cleanly. Each direction uses
    `-speed-timeout` (default `8s`).
  - The test runs both directions through every saved healthy link without repeating health
    probes, using the configured workers. A link is saved to the speed results file only when
    both download and upload succeed.
  - The destinations use explicit `-speed-down-url` / `-speed-up-url` overrides first; otherwise
    Cloudflare targets (`cloudflare.com` and subdomains) auto-select
    `https://speed.cloudflare.com/__down?bytes=<chosen download bytes>` and
    `https://speed.cloudflare.com/__up`. Other targets without both URLs show an unavailable
    message naming the missing flags.
  - Successful links are written to `results_*.md.speed-<down>-<up>.md` with a sanitized
    `.speed-<down>-<up>.details.md` sidecar for all results (for example
    `.speed-1m-256k.md`); the original results and details files are never modified. In the TUI,
    `q` / Ctrl+C cancels only the speed test and saves partial results.
  - After the speed test finishes, the tool asks the same paste question for its results file
    (when paste is enabled, at least one link succeeded, and you answer yes).

---

## Requirements

- **[Go 1.27+](https://go.dev/dl/)** installed (`go.mod` requires `go 1.27.0`).
- Internet access to fetch subscription lists and to reach the target test URL.
- Any of Windows, Linux or macOS. Windows is the primary tested platform, but the code is plain
  Go and builds and runs on Linux and macOS too.

---

## Installation & Build

The easiest way is a prebuilt binary from [GitHub Releases](https://github.com/HosseinBinaei/v2pingo/releases/latest)
— see [Releases](#releases-prebuilt-binaries) below. To build from source instead (`*.exe` files are
never committed to the repository), use the commands below.

> Replace the clone URL with your own fork if you are working on a copy.

### Releases (prebuilt binaries)

Every release is built automatically by GitHub Actions for all supported platforms, wrapped in a
zip (Windows) or tar.gz (Linux/macOS) archive and accompanied by a `checksums.txt` with SHA256
sums of every file:

| Archive | Platform |
|---|---|
| `v2pingo_<version>_windows_amd64.zip` | Windows 64-bit |
| `v2pingo_<version>_windows_arm64.zip` | Windows ARM64 |
| `v2pingo_<version>_linux_amd64.tar.gz` | Linux x86-64 |
| `v2pingo_<version>_linux_arm64.tar.gz` | Linux ARM64 (Raspberry Pi / ARM server) |
| `v2pingo_<version>_darwin_amd64.tar.gz` | macOS Intel |
| `v2pingo_<version>_darwin_arm64.tar.gz` | macOS Apple Silicon |

Each archive contains the binary next to `sub-input.txt`, `README.md` and `LICENSE`. The default
subscription list [`sub-input.txt`](sub-input.txt) is also attached to the release as a standalone
file, so you can read or update it without unpacking an archive.

Download the archive for your platform, extract it and run the `v2pingo` binary — no runtime
dependencies are needed (the binaries are fully static). Release builds include the `with_quic`
and `with_utls` tags, so Hysteria2 (QUIC) and VLESS/Trojan Reality (uTLS) work out of the box.
Because `sub-input.txt` sits beside the binary after extraction, the default subscriptions are
picked up automatically.

**Checking your version:** run `v2pingo -version` to print the release version the binary was
built from. At startup the program also compares its version with the newest GitHub release in
the background and, when a newer one exists, prints a single one-line hint (the check is
best-effort, never blocks the run and is skipped in `dev` builds).

**Cutting a release (maintainers):** the whole process is two commands — GoReleaser
([`.goreleaser.yaml`](.goreleaser.yaml)) does the rest inside
[`.github/workflows/release.yml`](.github/workflows/release.yml):

```bash
git tag v1.0.0
git push origin v1.0.0
```

### Windows

1. Install Go from [go.dev/dl](https://go.dev/dl/) and open a new **PowerShell** window
   (`go version` should print `go1.27` or newer).
2. Clone and build:

```powershell
git clone https://github.com/HosseinBinaei/v2pingo.git
cd v2pingo
go build -tags "with_quic,with_utls" -o v2pingo.exe ./cmd/v2pingo
```

3. Run it:

```powershell
.\v2pingo.exe
```

> If PowerShell blocks the build or run, allow local scripts for the current session with
> `Set-ExecutionPolicy -Scope Process Bypass`.

### Linux

1. Install Go (either the distro package or the official tarball):

```bash
# Debian / Ubuntu
sudo apt update && sudo apt install -y golang-go

# Fedora / RHEL
sudo dnf install -y golang
```

If your distro ships an older Go than 1.27, install the official tarball instead:

```bash
curl -LO https://go.dev/dl/go1.27.0.linux-amd64.tar.gz   # use linux-arm64 on ARM
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf go1.27.0.linux-amd64.tar.gz
export PATH=$PATH:/usr/local/go/bin
```

2. Clone and build:

```bash
git clone https://github.com/HosseinBinaei/v2pingo.git
cd v2pingo
go build -tags "with_quic,with_utls" -o v2pingo ./cmd/v2pingo
```

3. Run it:

```bash
./v2pingo
```

### macOS

1. Install Go with [Homebrew](https://brew.sh) (or the official installer from
   [go.dev/dl](https://go.dev/dl/)):

```bash
brew install go
```

2. Clone and build:

```bash
git clone https://github.com/HosseinBinaei/v2pingo.git
cd v2pingo
go build -tags "with_quic,with_utls" -o v2pingo ./cmd/v2pingo
```

3. Run it:

```bash
./v2pingo
```

> On Apple Silicon (M-series) the build is native `arm64` automatically; Intel Macs build
> `amd64`.

### Cross-compiling (build for any OS)

Go cross-compiles with no extra toolchain, so from any single machine you can produce binaries
for every target. Set `GOOS` (operating system) and `GOARCH` (CPU architecture):

| Target | `GOOS` | `GOARCH` | Output |
|---|---|---|---|
| Windows 64-bit | `windows` | `amd64` | `v2pingo.exe` |
| Windows ARM64 | `windows` | `arm64` | `v2pingo.exe` |
| Linux x86-64 | `linux` | `amd64` | `v2pingo` |
| Linux ARM64 (Raspberry Pi / ARM server) | `linux` | `arm64` | `v2pingo` |
| macOS Apple Silicon | `darwin` | `arm64` | `v2pingo` |
| macOS Intel | `darwin` | `amd64` | `v2pingo` |

Bash / macOS / Linux:

```bash
# Windows executable from Linux/macOS
GOOS=windows GOARCH=amd64 go build -tags "with_quic,with_utls" -o v2pingo.exe ./cmd/v2pingo

# Linux ARM64 (e.g. Raspberry Pi / ARM server)
GOOS=linux GOARCH=arm64 go build -tags "with_quic,with_utls" -o v2pingo-arm64 ./cmd/v2pingo

# macOS Apple Silicon
GOOS=darwin GOARCH=arm64 go build -tags "with_quic,with_utls" -o v2pingo-darwin-arm64 ./cmd/v2pingo
```

PowerShell (Windows):

```powershell
# Linux executable from Windows
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -tags "with_quic,with_utls" -o v2pingo ./cmd/v2pingo

# Build every desktop target at once
$env:CGO_ENABLED="0"
foreach ($t in @(@("windows","amd64"),@("linux","amd64"),@("linux","arm64"),@("darwin","arm64"))) {
  $env:GOOS=$t[0]; $env:GOARCH=$t[1]
  $ext = if ($t[0] -eq "windows") { ".exe" } else { "" }
  go build -tags "with_quic,with_utls" -o "v2pingo-$($t[0])-$($t[1])$ext" ./cmd/v2pingo
}
```

### Build from source (any OS)

All source builds must include the `with_quic` and `with_utls` tags, otherwise sing-box
disables Hysteria2 (QUIC) and VLESS/Trojan Reality (uTLS) at runtime and those configs show
up as `core-error`. Use `go install` to place the binary in your `GOBIN` (`$HOME/go/bin` by default):

```bash
go install -tags "with_quic,with_utls" ./cmd/v2pingo
```

---

## Quick Start & Usage

Run the tool from the directory that contains `sub-input.txt`, so the subscription list and the
`cache/` and `results/` folders are created next to it.

### 1. Default run

Reads the subscription URLs listed in `sub-input.txt`, extracts all supported configurations,
deduplicates them, and tests against `https://cp.cloudflare.com/generate_204` with 200 workers:

```bash
# Linux / macOS
./v2pingo

# Windows
.\v2pingo.exe
```

Before anything is fetched the tool asks whether to refresh the subscription files or reuse the
copies cached in `cache/` — see [Subscription Cache](#subscription-cache-cache).

### 2. Custom target URL & concurrency

Test against Google with 200 concurrent workers and a 10-second timeout:

```bash
./v2pingo -url https://www.google.com/generate_204 -c 200 -timeout 10s
```

### 3. Custom subscriptions

Disable the subscription file and test only your own subscription URLs:

```bash
./v2pingo -default-subs=false -sub "https://example.com/mysub.txt"
```

Pass multiple custom subscriptions either by repeating `-sub` or using comma-separated values:

```bash
./v2pingo -sub "https://site1.com/sub.txt" -sub "https://site2.com/sub.txt"
./v2pingo -sub "https://site1.com/sub.txt,https://site2.com/sub.txt"
```

### 4. Use another subscription file

Point the tool at a subscription list stored somewhere else:

```bash
./v2pingo -sub-file "/path/to/my-subs.txt"
```

### 5. Verbose logging

Show failed tests in addition to successful ones:

```bash
./v2pingo -v
```

### 6. Publishing results (opt-in)

Once the results file is saved, `v2pingo` asks before publishing anything:

```text
Saved 42 HTTP 2xx configuration(s) to results/results_20261009_183039.md
Upload the saved results to a paste service and get a shareable link? [y/N]: y
Paste link: https://paste.rs/AbCdE
```

Answer `y`, `Y`, `yes`, `YES` or `Yes` to upload; **anything else** (including pressing Enter,
or running non-interactively) keeps the results local and prints `Skipped paste upload.`

If the upload itself fails, the reason is printed and the tool asks again:

```text
Warning: failed to upload results file: ...
Upload failed. Retry uploading? [y/N]: y
Paste link: https://paste.rs/AbCdE
```

Answering anything other than `y` / `yes` ends the run with the results still saved locally
(`Giving up on paste upload; results remain saved locally.`).

#### Automatic fallback services

The upload does not depend on a single service. paste.rs is tried first; if it fails with any
HTTP error, timeout, DNS/TLS problem or connectivity issue, the same file is automatically
tried against the next service, in order:

1. [paste.rs](https://paste.rs/) — raw POST body, the link comes back in the response.
2. [paste.c-net.org](https://paste.c-net.org/) — same raw POST body style.
3. [dpaste.org](https://dpaste.org/) — form API (`content` field, plain text).

The printed `Paste link:` may therefore come from any of the three. If every service fails,
the error message lists each endpoint that was tried, and you can retry or give up as usual.

Skip the question altogether, or send it to another paste service that follows the same API
(a custom `-paste-url` endpoint is used alone, without the built-in fallbacks):

```bash
./v2pingo -paste=false
./v2pingo -paste-url "https://my-paste.example.com/"
```

> The uploaded file contains working proxy share links (credentials included) and the paste
> link is public, so only answer yes when you intend to share them.

### 7. Optional post-run download/upload speed test

After the results are saved and the paste question is resolved (uploaded, skipped, disabled, or
given up after a failed retry), `v2pingo` offers one more optional check on the saved healthy links:

```text
Run a download/upload speed test on the saved healthy links? [y/N]: y
Download size [1MB]: 1MB
Upload size [256KB]: 256KB
Running speed test (down 1MB, up 256KB) on 42 saved link(s) via https://speed.cloudflare.com/__down?bytes=1048576 and https://speed.cloudflare.com/__up...
[✓ SPEED] [vless] 203.0.113.10:443 - ↓ 12.40 Mbps (1048576 B), ↑ 8.20 Mbps (262144 B)
Speed test complete: 37/42 succeeded, 5 failed (down 1MB, up 256KB, 1.2s).
Speed results: results/results_20261009_183039.md.speed-1m-256k.md
Speed details: results/results_20261009_183039.md.speed-1m-256k.details.md
```

- The test runs only on the links already saved from healthy configs; health probes are not
  repeated. Each config measures download and upload; a config is healthy/saved in the speed
  results file only when both directions succeed.
- Sizes are free-form: a byte count or a `B`, `KB`, `KiB`, `MB`, `MiB`, `K` or `M` suffix
  (powers of 1024). Defaults are `1MB` download and `256KB` upload; caps are `64MB` download
  and `16MB` upload. A blank input uses the default. Invalid answers are re-prompted; EOF aborts
  cleanly. `-speed-down-bytes` / `-speed-up-bytes` set the prompt defaults, and each direction
  uses `-speed-timeout` (default `8s`); raise it for large sizes. The concurrency is the same
  `-c` / TUI workers value used for the main run.
- Destinations: explicit `-speed-down-url` / `-speed-up-url` win when set. Otherwise Cloudflare
  targets (`cloudflare.com` and subdomains) auto-select
  `https://speed.cloudflare.com/__down?bytes=<download bytes>` and
  `https://speed.cloudflare.com/__up`. Other targets without both explicit URLs print an
  unavailable message naming the missing flags instead of silently using a hardcoded domain.
- Outputs are separate from the originals:
  - `results_*.md.speed-<down>-<up>.md` — raw links whose test succeeded in both directions
    (empty when none succeeded). Size slugs look like `1m`, `256k` or `512b`, so the defaults
    above produce `.speed-1m-256k.md`.
  - matching `.speed-<down>-<up>.details.md` — sanitized results table (result, per-direction
    bytes/speed/time and error, never credentials or raw share links) for every tested config.
- Once the speed test finishes, the tool asks the same paste question for its results file
  (`results_*.md.speed-<down>-<up>.md`) when paste is enabled and at least one link succeeded.
  In the TUI the link is shown in the speed test panel.
- Answering anything other than `y` / `yes` (or EOF in non-interactive runs) prints
  `Skipped speed test.` and exits exactly like before. In the TUI, answering no keeps the done
  screen in its normal `Enter = new run · q = quit` state; while the speed test is running,
  `q` / Ctrl+C stops only the speed test, saves partial results, and returns to the done screen
  with a summary.

---

## How a test works (two-phase)

Each configuration is tested in two phases to avoid paying the full sing-box setup cost for
every dead node:

1. **Phase 1 — TCP precheck.** A cheap raw TCP dial to the proxy's own `host:port` (capped at
   2 seconds total, or the test timeout, whichever is smaller). On a lossy path a single SYN can
   drop, so the precheck makes two short attempts within that same budget. Nodes that cannot even
   accept a TCP connection fail fast here, before any sing-box instance or HTTP request is
   created. UDP-based transports (**WireGuard**, **Hysteria2**) and local **direct** outbounds
   never need a TCP precheck and are skipped straight to phase 2.
2. **Phase 2 — end-to-end HTTP probes.** An ephemeral in-process sing-box `Box` is created once
   with a single outbound (or WireGuard endpoint), an `http.Client` is routed through that
   outbound's `DialContext` with keep-alives disabled, and independent `GET` requests are sent to
   the target URL (default **3**, `-attempts`; default target
   `https://cp.cloudflare.com/generate_204`, a redirect-free 204 endpoint). Latency is measured
   until the response headers arrive (TTFB): the first 4 KiB of a 2xx body is still read to prove
   data flows, but its download time is not counted, so a slow or large target page does not make
   the node look slow. The first probe gets the full first-probe budget
   and carries the handshake cost. When it succeeds, the remaining probes run in parallel; when it
   fails, each retry is capped at `4s` and probing stops once enough probes failed that the node
   cannot reach `-min-success` (so two failed probes end the default 3-probe test). Reports
   count only the probes that actually ran, so an early stop shows the real denominator (for
   example `0/2 probes`, not `0/3`). Every probe
   must return an HTTP **2xx** status to count as successful; a non-2xx response, timeout,
   TLS/DNS error or body-read failure is a failed probe. The result records:
   - `attempts`, successful probe count and success rate;
   - p50, p95, min/max latency, median TTFB and jitter (standard deviation);
   - quality: `healthy`, `flaky`, `dead`, `core-error` (sing-box rejected the config) or
     `unreachable` (TCP precheck failed).

The health phase never runs a throughput pass. After the results are saved and the paste
question is resolved, the optional post-run speed test can measure download and upload
throughput on those saved healthy links (see section 7 above).

A configuration is saved only when it is **healthy**: at least one probe returned HTTP 2xx and
the success rate is at least `-min-success` (default `0.5`). With the default 3 probes this means
a majority (2/3) must succeed; use `-min-success 0.8` if you require all 3 (3/3). A sidecar detailed report
(`results_*.md.details.md`, credentials excluded) records every result including flaky and
failed nodes, while `results_*.md` keeps only the raw healthy share links.

---

## Subscription List File (`sub-input.txt`)

The list of subscriptions to test lives in a plain-text file in the project root. One URL per
line:

```text
# comments and blank lines are ignored
https://raw.githubusercontent.com/barry-far/V2ray-Config/main/All_Configs_Sub.txt
https://raw.githubusercontent.com/ebrasha/free-v2ray-public-list/blob/main/V2Ray-Config-By-EbraSha-All-Type.txt
```

Add or remove lines to change which subscriptions are fetched — every remaining line is
downloaded and tested. If the file does not exist next to the working directory, the directory
of the `v2pingo` executable is checked as a fallback, and `-sub-file <path>` can point anywhere.

---

## Subscription Cache (`cache/`)

Every subscription source is downloaded once and stored in the `cache/` directory, one file per
source URL. Nothing is fetched and no test starts before the cache question is answered, so a
run either refreshes the sources or reuses the files of an earlier run.

The very first run finds no cache and downloads without asking:

```text
No cached subscriptions; downloading fresh copies.
```

Every later run shows what is available and asks:

```text
Cache: 13 file(s), newest 2026-10-15 09:12:44.
Refresh subscriptions from their source links? [y/N]:
```

- Answer `y` / `yes` to download every source again and refresh the cache with the new payloads.
  Cached copies of sources that are no longer listed in `sub-input.txt` are removed, so after a
  refresh the directory mirrors the current source list; a source that fails to download keeps
  its previous file for a later run.
- **Any other answer** — `n`, Enter, or a non-interactive run without an interactive prompt —
  reuses the cached files. Sources that are still missing from the cache are downloaded once
  and added to it.
- Each cache file is named after its source (`host-path-<hash>.txt`), so a source always maps to
  the same file and two different sources can never collide.
- The question is skipped when `cache/` is still empty, and `-cache=false` disables the cache
  entirely: every run downloads fresh copies and nothing is read from or written to disk.
- Store the cache somewhere else with `-cache-dir <path>`. A `cache` directory next to the
  executable is also found when the tool is started from another working directory.
- The directory only holds downloaded subscription payloads, it is ignored by Git, and you can
  delete it at any time to start from scratch.
- In the TUI the question is asked before the form appears, and the form shows where the sources
  of the run will come from (`sources: cached files in cache` or
  `sources: fresh download from the subscription URLs`).

---

## CLI Options

| Flag | Type | Default | Description |
|---|---|---|---|
| `-url` | `string` | `https://cp.cloudflare.com/generate_204` | Target test URL for end-to-end HTTP GET verification; a redirect-free 204 endpoint keeps the measured latency close to the real round trip. |
| `-c` | `int` | `200` | Concurrency level (1–200 worker goroutines; default 200). |
| `-timeout` | `duration` | `30s` | Total timeout budget per configuration for all health probes. |
| `-attempts` | `int` | `3` | HTTP probe attempts per configuration (1–10) used for success rate, percentiles and jitter. |
| `-min-success` | `float` | `0.5` | Minimum fraction of 2xx probes (0–1) required for a config to count as healthy and be saved. |
| `-speed` | `bool` | `true` | Offer an optional post-run download/upload speed test on the saved healthy links; `false` disables the offer. |
| `-speed-timeout` | `duration` | `8s` | Timeout for each download/upload speed measurement. |
| `-speed-down-url` | `string` | *(empty)* | Download speed-test URL override; empty auto-selects for Cloudflare targets and shows unavailable for other targets. |
| `-speed-up-url` | `string` | *(empty)* | Upload speed-test URL override; empty auto-selects for Cloudflare targets and shows unavailable for other targets. |
| `-speed-down-bytes` | `int64` | `1048576` | Default download payload size in the post-run speed-test prompt (max 64MB). |
| `-speed-up-bytes` | `int64` | `262144` | Default upload payload size in the post-run speed-test prompt (max 16MB). |
| `-batch` | `int` | `5000` | Configs parsed/tested per batch (bounds RAM; results are appended incrementally). |
| `-tui` | `bool` | `true` | Launch interactive terminal UI when stdout is a TTY; use `-tui=false` to force plain CLI mode. |
| `-default-subs` | `bool` | `true` | Include the subscription URLs listed in the subscription file. |
| `-sub-file` | `string` | `sub-input.txt` | Path to the subscription list file (one URL per line). |
| `-sub` | `string` | *(empty)* | Custom subscription URL(s) (repeatable or comma-separated). |
| `-cache` | `bool` | `true` | Ask whether to reuse the cached subscription files; `false` disables the cache and always downloads fresh copies. |
| `-cache-dir` | `string` | `cache` | Directory that keeps the fetched subscription files. |
| `-types` | `string` | *(empty)* | Comma-separated config types to test (`vmess`, `vless`, `trojan`, `shadowsocks`/`ss`, `socks`/`socks5`, `hysteria2`/`hy2`, `wireguard`/`wg`). Empty tests everything and asks on the TUI type-filter screen; a value skips that screen and filters right after the fetch. |
| `-v`, `-verbose` | `bool` | `false` | Enable verbose output (prints failed tests). |
| `-version` | — | — | Print the version (`dev` for plain `go build` outputs, the release tag for release binaries) and exit. |
| `-paste` | `bool` | `true` | Ask whether to upload the saved results file to the paste service (`false` never asks). |
| `-paste-url` | `string` | `https://paste.rs/` | Paste service endpoint used when `-paste` is enabled. The default gets automatic fallbacks (paste.c-net.org, then dpaste.org); a custom endpoint is used alone. |

---

## Workers & Timeout

- `-c` sets how many configurations are tested concurrently. The default is `200` (the maximum
  allowed; valid range `1`–`200`). Use a lower value only if you explicitly want to cap resource
  usage on a small machine.
- `-timeout` is the total time budget for all health probes of one configuration. The default is
  `30s`; with the default 3 probes the remaining budget is divided fairly, so the first probe gets
  about 10 seconds and fast probes leave more time for the remaining ones. Speed tests use their
  own `-speed-timeout` (default `8s`).

---

## Terminal UI (TUI)

By default `v2pingo` starts an interactive [Bubble Tea](https://github.com/charmbracelet/bubbletea)
UI when stdout is a terminal (`-tui=true`):

- The cache question is asked first in the terminal, then a form opens showing where the sources
  come from (`sources: cached files in cache` or `sources: fresh download from the subscription URLs`).
- When the background update check finds a newer release, the same one-line notice is shown at the
  top of the setup screen instead of being printed.
- Fill in target URL, concurrency (1–200, default 200), timeout, subscriptions, then run. Live
  progress, the summary, the results-file path and the optional paste upload are all shown on the
  done screen (`y` = upload/retry, any other key = skip/give up). After the paste decision is
  finished, the done screen asks whether to run an optional download/upload speed test on the
  saved healthy links; `y` opens a form prefilled with the download and upload size defaults
  (Tab switches fields, Enter validates and starts, Esc returns), and the speed screen shows live
  results and lets `q` / Ctrl+C cancel only the speed test while saving partial results. A
  completed or stopped speed test returns to the done screen with its summary and preserves the
  original results and paste link; paste of the speed-test results file is offered when paste is
  enabled and at least one link succeeded.
- Test-quality settings such as `-attempts`, `-min-success`, `-speed` and the speed overrides are
  supplied as CLI flags and applied to TUI runs; they do not have separate form fields.
- After Enter, the sources are fetched and a **Type Filter** screen lists every config type
  actually present with its count (all pre-checked). Toggle types with `space`, flip all with
  `a`, and press `Enter` to test only the selected types — unselected types are never parsed
  or tested. Passing `-types` on the command line skips this screen and applies the filter
  directly.

Force non-interactive CLI mode (CI, scripts, piping) with:

```bash
./v2pingo -tui=false
./v2pingo -tui=false -paste=false -cache=false -c 200
```

---

## Android app

The `android/` folder holds a Kotlin/Compose app that wraps the same Go core. The bundled default
sources from the repository's [`sub-input.txt`](sub-input.txt) (synced into the APK at build time)
are loaded automatically in the background and are never shown in the UI: the scan screen lists
the config types with their link counts, and the user picks protocols and starts scanning. Users
can add their own subscription URLs or config links at any time (from the scan screen, the Servers
tab, or the "Add new config" button on the Home screen while connected); their links are merged
with the defaults unless the "Default sources" switch is turned off. The Go core is exposed to the
app through the gomobile-bindable `mobile/` package, which returns JSON snapshots that the app
polls. Healthy results and the selected server are kept on the device, so the server list and
quick connect survive an app restart. One malformed node from a public subscription cannot take
the app down: panics while testing a config become a failed result, and result snapshots are
written off the main thread. WireGuard and Hysteria2 links are excluded from the Android app
completely (not counted, tested or listed); the CLI still supports both types.

The app has two tabs. **Home** is the VPN dashboard: a large connect control, the selected
server card, and while connected the live upload/download speed and totals (from sing-box's
traffic manager), a throughput chart, the connection timer and the exit IP check (an HTTPS
request made through the proxy outbound). **Servers** lists the healthy nodes sorted by latency
with their protocol, latency and resolved IP; each row can be selected or connected directly.
The test flow (sources, config types, live progress) opens from either tab. Server rows and the
dashboard show the server IP, country flag and localized country name from bundled offline
[DB-IP Lite](https://db-ip.com) country databases (CC BY 4.0) that the Android workflow downloads
at build time; city, region and ISP are added from ipwho.is when reachable. The database files
are not committed to the repository.

The app is built entirely on GitHub Actions (no Android SDK or Android Studio is needed locally):
[`.github/workflows/android.yml`](.github/workflows/android.yml) builds `mobile/` into an AAR with
gomobile, compiles the APK with Gradle and uploads it as the `v2pingo-android-apk` artifact
(Actions → run → Artifacts, or `gh run download -n v2pingo-android-apk`). Install the APK on an
arm64 Android 7.0+ phone.

Signing: when the repository has the `KEYSTORE_BASE64`, `KEYSTORE_PASSWORD`, `KEY_ALIAS` and
`KEY_PASSWORD` secrets, the release APK is signed with that keystore so new builds install over
old ones; without them the build falls back to the debug key. The APK currently builds
`arm64-v8a` only.

Connecting: the server list and the Home power control route the phone through a healthy node.
The app starts a `VpnService` TUN and runs the same sing-box core in VPN mode (the `mobile` facade
adds a `Tunnel` API plus a small platform bridge for `OpenTun`, socket protection and
default-network updates). Client DNS is resolved over the proxy, private networks stay direct
and the app's own traffic is excluded from the tunnel. The TUN uses sing-box's pure-userspace
gVisor stack: the mixed/system stack routes TCP through a kernel listener inside the app, whose
replies bypass the TUN once the app excludes itself from its own VPN, which made apps fail while
the traffic counters still moved. The bootstrap DNS used to resolve the proxy server's domain is
read from the underlying non-VPN network, so reconnecting never points it at the tunnel's own DNS
servers. The default-network monitor never reports
the TUN network itself as the underlying network (which would leave outbound dials without a
usable interface). Android shows its VPN consent dialog on first use; the ongoing notification,
the Home power control and the in-app banner offer Disconnect, and connecting to another server
switches the tunnel without leaving the app. Split tunnelling, kill switch and automatic
reconnect are not part of this version.

---

## Batch Size, Batched Runs & Resume

### What is a batch?

A **batch** is a fixed-size slice of the extracted configurations. `v2pingo` never loads a whole
subscription into memory at once: it parses at most one batch of configs, tests them, appends
that batch's healthy links to the results file, records a checkpoint, frees the batch, and moves
on. The batch size defaults to **`5000`** and is controlled by `-batch`.

Change it with `-batch <N>`:

```bash
./v2pingo -batch 1000        # smaller batches, lower peak RAM
./v2pingo -batch 50000       # larger batches, fewer writes, more RAM
```

- **Smaller batches** (`-batch 500`–`1000`): lower peak memory and more frequent incremental
  saves, at the cost of more disk writes and checkpoint updates.
- **Larger batches** (`-batch 20000`+): fewer saves and slightly faster overall, but a higher
  memory ceiling — on a very large list this can reach hundreds of MB.
- Batch size affects **RAM and save/checkpoint granularity only** — it does not change how each
  individual test behaves or how fast a single test runs.
- The batch size is a CLI flag; in the TUI the default (`5000`) is always used. Use `-tui=false`
  with `-batch` when you want to change it.

### How batching, resume and cleanup work

- Only one batch of parsed configs lives in memory at a time.
- Each batch's healthy links are appended incrementally to
  `results/results_YYYYMMDD_HHMMSS.md`.
- A sidecar checkpoint file (`results_...md.checkpoint`) records completed batches so an
  interrupted run (`Ctrl+C`) can resume without re-testing finished batches.
- A sidecar detailed report (`results_...md.details.md`) records every result's probes,
  latency percentiles/TTFB/jitter, throughput and error text — already sanitized, with no
  share links or credentials.
- `cache/`, `results/` and checkpoint files are git-ignored and safe to delete at any time.

---

## Output Examples

### Live testing output

```text
[✓ SUCCESS] [#14] [vless] 104.21.58.12:443 - 182ms (HTTP 200) [3/3 probes (100%), p95 280ms, jitter 35ms; DL 12.40 Mbps; UP 1.80 Mbps]
[✓ SUCCESS] [#28] [trojan] sg.proxy-node.net:443 - 245ms (HTTP 200) [3/3 probes (100%), p95 310ms, jitter 40ms; DL 8.20 Mbps; UP 0.95 Mbps]
[✓ SUCCESS] [#35] [vmess] us-east.server.org:80 - 310ms (HTTP 204) [3/3 probes (100%), p95 390ms, jitter 50ms]
```

Flaky nodes (some 2xx probes but below the threshold) are shown as a distinct category even
without `-v`; with `-v` enabled, failures are displayed with sanitized reasons:

```text
[~ FLAKY] [#22] [shadowsocks] 203.0.113.9:19999 - flaky: 1/3 HTTP 2xx probes succeeded (33%, required 50%); last error: ...
[✗ FAILED] [#15] [vless] 198.51.100.2:443 - precheck: context deadline exceeded
```

### Final summary

```text
==================================================
TEST SUMMARY
==================================================
Total configs: 2480
Tested:        2480
Success:        185
Failed:        2295
Duration:      3m 42s
==================================================
Quality breakdown:
  Healthy:       185
  Flaky:         64
  Dead:          1309
  Core errors:   12
  Unreachable:   910
  Saved links:   185
Detailed report: results/results_20261009_183039.md.details.md
```

### Paste upload (opt-in)

```text
Saved 42 HTTP 2xx configuration(s) to results/results_20261009_183039.md
Upload the saved results to a paste service and get a shareable link? [y/N]: y
Paste link: https://paste.rs/AbCdE
```

Any other answer prints `Skipped paste upload.` and nothing is sent. A failed upload is reported
and followed by a retry question. Uploads fall back automatically from paste.rs to
paste.c-net.org and then dpaste.org when the primary service fails. On the TUI's done screen
the same questions are answered with a single key and a successful link appears as a `Paste:`
line.

### Post-run speed test (optional)

```text
Run a download/upload speed test on the saved healthy links? [y/N]: y
Download size [1MB]: 1MB
Upload size [256KB]: 256KB
Running speed test (down 1MB, up 256KB) on 42 saved link(s) via https://speed.cloudflare.com/__down?bytes=1048576 and https://speed.cloudflare.com/__up...
[✓ SPEED] [vless] 203.0.113.10:443 - ↓ 12.40 Mbps (1048576 B), ↑ 8.20 Mbps (262144 B)
Speed test complete: 37/42 succeeded, 5 failed (down 1MB, up 256KB, 1.2s).
Speed results: results/results_20261009_183039.md.speed-1m-256k.md
Speed details: results/results_20261009_183039.md.speed-1m-256k.details.md
```

Only saved healthy links are tested, with download and upload measurements per link and no health
probes. A link is written to the speed results file only when both directions succeed.
`-speed-down-url` / `-speed-up-url` override the destinations; Cloudflare targets otherwise use
`https://speed.cloudflare.com/__down?bytes=<download bytes>` and
`https://speed.cloudflare.com/__up`, while other targets require both flags. Answers other than
`y` / `yes` print `Skipped speed test.` and leave the original files untouched.

---

## Running Tests

Run the full Go unit and integration test suite with the same build tags used by CI and the
release builds:

```bash
go test -tags "with_quic,with_utls" ./...
```

Parser/subscription/reporter/paste unit tests run in a few seconds. The `cmd/v2pingo`
integration tests build a temporary binary and spin up local mock servers (including a minimal
SOCKS5 server), so give them a generous timeout on first run:

```bash
go test -tags "with_quic,with_utls" -timeout 120s ./cmd/v2pingo/ -v
go vet -tags "with_quic,with_utls" ./...
```

---

## Architecture Overview

```text
sub-input.txt (one URL per line) + custom -sub URLs
       │
       ▼
 [Source Cache]          ──► Reuse cache/ … or refresh it (asked first)
       │
       ▼
 [Fetcher & Normalizer]  ──► Plain / Base64 decode, GitHub blob rewrite
       │
       ▼
 [Parser & Deduplicator] ──► Parse VLESS / VMess / Trojan / SS / SOCKS / Hysteria2 / WireGuard
       │                     & build sing-box outbound (or endpoint) options
       ▼
 [Two-Phase Worker Pool] ──► Phase 1: raw TCP precheck (fail fast, skip for UDP protocols)
       │                  ──► Phase 2: ephemeral in-process Box + HTTP over DialContext
       │                     (zero open listening ports)
       ▼
 [Reporter & Sanitizer]  ──► Live progress & final summary
       │
       ▼
 [Paste Publisher]       ──► On "yes": POST results_*.md to a paste service
       │                     (paste.rs → paste.c-net.org → dpaste.org), print the link
```

---

## Privacy & Security Notes

- Test only subscriptions you trust. Subscription payloads are third-party proxy lists.
- `results/*.md` files contain working proxy share links **with credentials included**. They are
  git-ignored and stay local unless you explicitly answer `y` to the paste upload prompt.
- The paste link is public. Only upload when you intend to share those credentials.
- Logs never print passwords, UUIDs or Reality keys; live output shows only `host:port`,
  protocol, latency and aggregate quality/speed metrics. The `.details.md` sidecar also contains
  only protocol, `host:port`, metrics and error text — never the share link or credentials.
- Use `-paste=false` in scripts or on shared machines to guarantee nothing leaves the machine.

---

## Contributing

Issues and pull requests are welcome:

1. Fork the repo and create a feature branch.
2. Run `go vet -tags "with_quic,with_utls" ./...` and
   `go test -tags "with_quic,with_utls" -timeout 120s ./...` (integration tests need the longer
   timeout).
3. Keep `sub-input.txt` edits minimal and explain why a source was added or removed.
4. Do not commit `v2pingo.exe`, `cache/`, `results/`, `type-of-results/` or local subscription
   payloads — they are git-ignored.

---

## Disclaimer

This tool is for network measurement and debugging of proxies you are allowed to use. The
shipped `sub-input.txt` points to public third-party lists of unknown provenance and
availability; there is no guarantee any of them works, is stable or is safe. Users are
responsible for complying with local laws and the terms of the networks they test.

---

## License

MIT License — see [LICENSE](LICENSE).
