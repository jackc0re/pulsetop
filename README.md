# pulsetop

A minimal, fast system monitor for the terminal, in the spirit of btop, built with Go and
[Bubble Tea](https://github.com/charmbracelet/bubbletea). No admin rights needed on Windows.

Shows CPU usage (total and per core) and temperatures, GPU usage, temperature, VRAM, power and clocks,
memory and pagefile, network up/down graphs per adapter, disk space and throughput, and top CPU and GPU processes.

![pulsetop's focus layout with the terminal theme: CPU and GPU panels side by side with big load numbers, VRAM in GB, load and VRAM history graphs, a load bar per core and each device's busiest processes, and memory, disk and network panels below](docs/terminal-theme-focus.png)

<details>
<summary>Dashboard layout (press <code>m</code>)</summary>

![pulsetop's dashboard layout with the terminal theme: CPU, GPU, memory, disk and network panels with line-digit load numbers, per-core load tiles and graphs](docs/terminal-theme-dashboard.png)

</details>

Both screenshots use the `terminal` theme, which takes its colors from your terminal's own color scheme.

## Install

### Download a prebuilt exe

Grab the latest `.exe` from [Releases](https://github.com/jackc0re/pulsetop/releases/latest):

| File | For |
|---|---|
| `pulsetop_<version>_windows_amd64.exe` | Windows 10/11 on Intel or AMD (most PCs) |
| `pulsetop_<version>_windows_arm64.exe` | Windows on ARM (Snapdragon) |

Rename it to `pulsetop.exe`, put it in a folder on your `PATH` (or next to where you run it), and
start `pulsetop`. No installer and no admin rights needed. To check the download, compare its hash
with `SHA256SUMS.txt` from the same release:

```powershell
Get-FileHash .\pulsetop_0.8.0_windows_amd64.exe -Algorithm SHA256
```

To update, download the newer `.exe` and replace the old one (quit pulsetop first). Your settings in
`%APPDATA%\pulsetop\config.toml` are kept.

### Build with Go

Needs Go 1.26 or newer. pulsetop is pure Go (no cgo), so it builds to one static `.exe`:

```sh
go install github.com/jackc0re/pulsetop/cmd/pulsetop@latest
# or, from a checkout
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o pulsetop.exe ./cmd/pulsetop
```

`go install` puts it in `%USERPROFILE%\go\bin`; run the same command again to update.

## Use

```sh
pulsetop                 # 250 ms refresh by default
pulsetop -refresh 500ms   # 250ms to 5s
pulsetop --theme paper    # dusk, ember, glacier, phosphor, sakura, paper, terminal
pulsetop -layout dashboard # focus (default) or dashboard
pulsetop -term-bg         # keep the terminal's own background instead of the theme's
pulsetop -no-lhm         # don't read temperatures from LibreHardwareMonitor
pulsetop -lhm-url http://localhost:8085/data.json
```

The `terminal` theme uses your terminal's 16 ANSI colors and keeps its default foreground and background.

| Key | Action |
|---|---|
| `q`, `ctrl+c` | quit |
| `m` | switch between focus and dashboard |
| `t` | cycle themes |
| `+` / `-` | refresh faster / slower (250ms, 500ms, 1s, 2s, 5s) |
| `1` … `5` | toggle the cpu, gpu, mem, net, disks panels in dashboard |
| `←` / `→`, `n` | cycle the graphed network adapter |
| `c` | switch CPU process sorting between CPU usage and RAM |
| `g` | switch GPU process sorting between GPU utilization and VRAM |
| `h`, `?` | help |

Process sort keys work in both layouts. Each list starts sorted by utilization, highest first.

Layout, theme and refresh changes made with the keys are saved on exit to
`%APPDATA%\pulsetop\config.toml` on Windows, or `pulsetop/config.toml` under the
user configuration directory on other systems. Only the settings you changed while running are
written; comments and other lines in the file are kept. Command-line flags override saved values
for that run without being saved. Set `background = "terminal"` in the file to make `-term-bg`
permanent (useful on Windows Terminal before 1.22, which cannot restore its colors on exit).

## Layouts

- **Focus (default)** gives every device one panel that holds everything about it. CPU and GPU sit
  side by side: a large load number and bar, clocks, temperatures and power, a history graph and the
  device's own busiest processes. The CPU panel adds per-core loads; the GPU panel shows VRAM in GB
  next to the load, and each GPU process's VRAM. Memory, storage and network sit in a row below.
- **Dashboard** uses framed CPU, GPU, memory, disk and network panels with more detailed readings.
  Hidden panels give their space to the others. Both layouts adapt to terminal size.

To preview either layout at 120 × 40 cells, run `pulsetop -dump 2 -layout focus` or
`pulsetop -dump 2 -layout dashboard`. A truecolor terminal is recommended (Windows Terminal, Herdr).

## Where the numbers come from

| Panel | Source | Notes |
|---|---|---|
| CPU | kernel time deltas (`NtQuerySystemInformation` via gopsutil) | same "% Processor Time" counter as Task Manager |
| GPU | NVIDIA NVML (`nvml.dll`, loaded at runtime, no cgo) | VRAM used excludes driver-reserved memory, like `nvidia-smi`; NVIDIA only for now |
| Memory | `GlobalMemoryStatusEx`, pagefile counters | |
| Network | per-adapter byte counters | rates = delta / real elapsed time, decimal units (1 KB/s = 1000 B/s) |
| Disks | `GetDiskFreeSpaceEx` per volume | unresponsive (e.g. disconnected network) drives are skipped for 60 s |
| Temperatures | [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor) web server | CPU Tctl/Tdie and per-CCD, GPU hot spot |

Every source runs in its own goroutine with a timeout, so a slow sensor never freezes the UI. A source that
fails shows a short error in the footer and an empty stretch in its graph instead of stale values.

## CPU temperature on Windows

Windows has no admin-free way to read CPU temperatures. pulsetop reads them from LibreHardwareMonitor's
local web server:

1. `winget install LibreHardwareMonitor.LibreHardwareMonitor`
2. Start it once as admin. Under **Options**, enable *Run On Windows Startup*, *Start Minimized* and
   *Minimize To Tray*; under **Options → Remote Web Server**, click *Run* (port 8085).

Everything else works without it. Focus omits unavailable temperatures and the dashboard CPU panel
shows `temp n/a`.

## Resource use

Measured on a Ryzen 9 5900X (24 threads) / RTX 3070 / Windows 11 at the default 250 ms refresh:
about **3.7 % of one core** (0.15 % of the whole machine) and about **100 MB** private memory. The Go
heap is about 20 MB; the rest is system libraries (NVIDIA's `nvml.dll`, the PDH performance counters
used for per-process GPU load, the console). One frame renders in under 1 ms.

Values that change slowly are sampled less often whatever the refresh: free disk space every 5 s,
LibreHardwareMonitor and the top-process lists every second. A slower refresh saves little (about
2.9 % of one core at 1 s): most of what remains is fixed, chiefly Bubble Tea polling the Windows
console for keys every 10 ms.

## Development

```sh
go vet ./...
go test -race ./...
pulsetop -dump 3   # print 3 rendered frames (120x40) with the real collectors, then exit
```

Layout: `cmd/pulsetop` (flags, wiring), `internal/metrics` (snapshot types, ring buffer),
`internal/collect` (collectors and the hub that runs them), `internal/sensors` (LibreHardwareMonitor),
`internal/ui` (Bubble Tea model, focus and dashboard layouts), `internal/ui/widgets` (braille and block graphs, meters,
line digits, box, theme). See [PLAN.md](PLAN.md) for the design and what's next (Linux,
HWiNFO, AMD/Intel GPUs).
