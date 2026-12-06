# pulsetop

A minimal, fast system monitor for the terminal, in the spirit of btop, built with Go and
[Bubble Tea](https://github.com/charmbracelet/bubbletea). No admin rights needed on Windows.

Shows CPU usage and temperature, GPU usage, temperature and VRAM, memory, network up/down graphs and disk space.

> Status: early scaffold. See [PLAN.md](PLAN.md).

## CPU temperature on Windows

Windows has no admin-free way to read CPU temperatures. pulsetop reads them from
[LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor)'s local web server:

1. `winget install LibreHardwareMonitor.LibreHardwareMonitor`
2. Start it once as admin. Under **Options**, enable *Run On Windows Startup*, *Start Minimized* and
   *Minimize To Tray*; under **Options → Remote Web Server**, click *Run* (port 8085).

Everything else works without it.
