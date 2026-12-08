# pulsetop plan

A minimal, fast, good-looking system monitor in the spirit of btop, built with Go + Bubble Tea + Lip Gloss.
Runs **without admin rights on Windows**, and runs well inside the Herdr app.

Agreed with the user on 2026-12-06. Developed **on Windows** (`~/projects/pulsetop`), because the sensors
(NVML, Windows counters, LibreHardwareMonitor) can only be tested on the real machine. Claude orchestrates
PI/Codex workers via the herdr-orchestrate skill.

Target machine: AMD Ryzen 9 5900X (12C/24T), NVIDIA RTX 3070 (8 GB), Windows 11.

## Panels

| Panel | Shows | Source (no admin) |
|---|---|---|
| CPU | total % + per-core bars, history graph, clock, **temp** (Tctl/Tdie, CCD1/CCD2) | gopsutil (NtQuerySystemInformation); temp from LibreHardwareMonitor |
| GPU | utilization %, temp, VRAM used/total, power, clocks, history graph | NVML (`nvml.dll`), loaded with `syscall.LoadDLL`, no cgo |
| Memory | used/total, %, swap/pagefile | gopsutil (`GlobalMemoryStatusEx`) |
| Network | per-adapter download/upload rate graphs, session totals | gopsutil (`GetIfTable2`), rates from counter deltas |
| Disks | each volume: used / free / total, % bar | gopsutil (`GetDiskFreeSpaceEx`) |

Out of scope for v1: process list, per-app network usage, disk I/O rates (maybe later).

## Decisions

- Module `github.com/jackc0re/pulsetop`, binary `pulsetop`. Pure Go, `CGO_ENABLED=0`, one static `.exe`.
- **CPU temperature:** Windows has no admin-free API for Ryzen temps (ACPI thermal zones and WMI were tested
  on the target machine: nothing). pulsetop reads them from **LibreHardwareMonitor**'s local web server
  (`http://localhost:8085/data.json`), which the user runs as an elevated login task (one UAC approval at
  setup, never again). LHM is free, open source and has no time limit. The temp source is an interface, so
  HWiNFO shared memory can be added later. Without LHM, the CPU temp shows `n/a` and a one-line hint.
- **Speed:** collectors run in their own goroutines on a ticker and publish an immutable `Snapshot`; the UI
  only renders the latest one. Default refresh 1 s, configurable down to 250 ms. Budget: under 1% CPU and
  under 30 MB RAM at 1 s. Slow sources (LHM HTTP, NVML) have timeouts and never block the UI.
- **Accuracy:** CPU % from kernel time deltas (same as Task Manager), network rates from byte-counter deltas
  divided by real elapsed time, GPU values straight from NVML.
- Graphs: own braille graph + gradient meter widgets (btop look), no chart library.
- Platforms: Windows first. Collectors sit behind interfaces with `_windows.go` files so Linux
  (`/proc`, hwmon, NVML `.so`) can be added later.

## LibreHardwareMonitor facts (measured on the target machine, 2026-12-06)

- LHM 0.9.6 (winget, portable), web server on port 8085. `testdata/lhm-data.json` is a real capture.
- A warm read of `data.json` takes ~4–5 ms (~105 KB); the first read after idle took ~225 ms. Use a ~1 s
  timeout, reuse the HTTP connection, never block the UI.
- Pick sensors by **SensorId**, not by display text: CPU `/amdcpu/0/temperature/2` = "Core (Tctl/Tdie)",
  `/4` = "CCD1 (Tdie)", `/5` = "CCD2 (Tdie)", `/6` = "CCDs Max", `/7` = "CCDs Average". Match the
  `/amdcpu/N/` (or `/intelcpu/N/`) prefix, not the exact index, where possible.
- Bonus: LHM also has **GPU Hot Spot** (`/gpu-nvidia/0/temperature/...`), which NVML doesn't expose. Show it
  in the GPU panel when LHM is available.
- Values are strings with units (`"64.8 °C"`); parse the number.

## Layout

```
cmd/pulsetop/          main: flags (refresh, theme), start
internal/metrics/      Snapshot types, ring buffer for history
internal/collect/      collectors: cpu, mem, disk, net, gpu (nvml_windows.go)
internal/sensors/      temperature sources: lhm (HTTP JSON), later hwinfo
internal/ui/widgets/   braille graph, meter bar, box with title, gradients
internal/ui/           Bubble Tea model, responsive panel layout, theme, keys
testdata/              captured LHM data.json, NVML values for tests
```

## Step 0 (Claude, not delegated)

`go mod init`, the layout above, and the **shared types and interfaces** so the parallel tasks don't touch
each other's files: `metrics.Snapshot` (CPU, GPU list, Mem, Net per adapter, Disk per volume, Temps),
`metrics.Ring[T]`, `collect.Collector` (`Collect(ctx) error` filling its part of the snapshot),
`sensors.TempSource`. Commit and push before spawning workers.

## Tasks

| # | Task | Tier / worker | Depends on | Files |
|---|---|---|---|---|
| 1 | CPU, memory, disk, network collectors with rates; tests with fake counters | T2 pi1 | 0 | internal/collect/{cpu,mem,disk,net}*.go |
| 2 | NVML GPU collector via `syscall.LoadDLL` (init, device count, utilization, temp, memory, power, clocks; graceful when no NVIDIA GPU) | T3 Codex | 0 | internal/collect/gpu*.go |
| 3 | LibreHardwareMonitor client: parse the `data.json` sensor tree, find CPU Tctl/Tdie + CCD temps, timeout, fixture tests | T2 pi2 | 0 (fixture: testdata/lhm-data.json) | internal/sensors/ |
| 4 | Widgets: braille history graph, gradient meter, titled box, theme colors; golden-output tests | T2 pi3 | 0 | internal/ui/widgets/ |
| 5 | TUI: panel layout that adapts to the terminal size, refresh loop, keys (quit, refresh rate, toggle panels), help line | T2 pi | 1–4 | internal/ui/, cmd/pulsetop |
| 6 | Measure CPU/RAM use of pulsetop, compare numbers against Task Manager / nvidia-smi / LHM, Gemini visual check of screenshots, README | Claude | 5 | — |

Tasks 1–4 run in parallel. Codex reviews every T2+ task before it's accepted.

## Later

- Linux collectors, process list, disk I/O, HWiNFO temp source, AMD/Intel GPUs (D3DKMT), themes config file

## Backlog

- **GPU processes by VRAM** (user, 2026-12-08): the biggest VRAM user should be at the top of the GPU
  process table. Today `topGPUProcesses` (`internal/collect/procs.go`) sorts by `UtilPct`, then PID, and
  then keeps the top 32, so with most processes at 0% the order is effectively by PID, and a big VRAM user
  can fall off the list. To decide: sort by VRAM only, or by load first with VRAM breaking ties (busy
  processes stay on top, idle ones are ordered by VRAM). Sort before the top-32 cut, and update
  `TestTopGPUProcesses`.
