// Package metrics holds the data types shared by collectors and the UI.
//
// A Snapshot is immutable once published: collectors always allocate fresh
// slices and never modify a Snapshot (or its slices) after handing it over.
package metrics

import "time"

// Snapshot is one consistent view of every metric pulsetop shows.
type Snapshot struct {
	Time   time.Time // when the hub last merged a collector result
	CPU    CPU
	GPUs   []GPU // one per GPU; empty when there is no supported GPU
	Mem    Mem
	Net    []NetIface // one per adapter, stable order (by name)
	Disks  []Disk     // one per volume, stable order (by mount point)
	Temps  Temps
	DiskIO DiskIO // whole-machine disk throughput
	Procs  Procs  // busiest processes, sampled at most once a second
	// Errors maps a collector name to its last error ("" entries are removed).
	// A collector that fails keeps its previous values in the snapshot.
	Errors map[string]string
}

// CPU is the processor's load. Percentages are 0–100.
type CPU struct {
	Model         string // e.g. "AMD Ryzen 9 5900X 12-Core Processor"
	PhysicalCores int
	LogicalCores  int
	TotalPct      float64   // whole-machine busy %, from kernel time deltas
	PerCorePct    []float64 // per logical core, len == LogicalCores
	FreqMHz       float64   // current (or nominal, if current is unavailable) clock
}

// GPU is one graphics card. Fields the driver doesn't report are left zero
// and the matching Has* flag is false.
type GPU struct {
	Index        int
	Name         string  // e.g. "NVIDIA GeForce RTX 3070"
	UtilPct      float64 // core utilization 0–100
	MemUtilPct   float64 // memory controller utilization 0–100
	TempC        float64
	MemUsed      uint64 // bytes
	MemTotal     uint64 // bytes
	PowerW       float64
	PowerLimitW  float64
	ClockCoreMHz float64
	ClockMemMHz  float64
	FanPct       float64
	HasTemp      bool
	HasPower     bool
	HasFan       bool
}

// Mem is physical memory and the pagefile/swap, in bytes. Percentages are 0–100.
type Mem struct {
	Total     uint64
	Used      uint64
	Available uint64
	UsedPct   float64
	SwapTotal uint64
	SwapUsed  uint64
	SwapPct   float64
}

// NetIface is one network adapter. Rates are bytes per second over the real
// elapsed time between two samples; totals are bytes since pulsetop started.
type NetIface struct {
	Name    string
	RxBps   float64
	TxBps   float64
	RxTotal uint64
	TxTotal uint64
}

// Disk is one mounted volume, in bytes. UsedPct is 0–100.
type Disk struct {
	Mount   string // e.g. "C:"
	FSType  string // e.g. "NTFS"
	Total   uint64
	Used    uint64
	Free    uint64
	UsedPct float64
}

// TempReading is one temperature sensor.
type TempReading struct {
	Label   string // short label for the UI, e.g. "Tctl", "CCD1", "Hot Spot"
	Celsius float64
	Index   int // device index (CPU socket or GPU index)
}

// Temps are temperatures from an external sensor source (e.g. LibreHardwareMonitor).
type Temps struct {
	Source    string        // e.g. "LibreHardwareMonitor"; "" when none configured
	Available bool          // false: source not reachable, show "n/a" and a hint
	CPU       []TempReading // main reading first (Tctl/Tdie), then CCDs
	GPU       []TempReading // extra GPU temps NVML lacks, e.g. "Hot Spot"
}

// DiskIO is the combined read and write throughput of all physical disks, in
// bytes per second over the real elapsed time between two samples.
type DiskIO struct {
	ReadBps  float64
	WriteBps float64
}

// Procs lists the busiest processes. Both lists are sorted busiest first and
// hold at most a handful of entries; either may be empty (e.g. the GPU source
// is unavailable). Sampled is when the lists were last computed.
type Procs struct {
	Sampled time.Time
	Total   int       // number of running processes
	CPU     []ProcCPU // by CPUPct, descending
	GPU     []ProcGPU // by UtilPct, descending
}

// ProcCPU is one process's processor load. CPUPct is a share of the whole
// machine (0–100, like Task Manager), not of one core.
type ProcCPU struct {
	PID      uint32
	Name     string // executable name, e.g. "chrome.exe"; grouped processes are not merged
	CPUPct   float64
	MemBytes uint64 // working set
	Threads  int
}

// ProcGPU is one process's GPU load, summed over its engines of one kind.
type ProcGPU struct {
	PID       uint32
	Name      string
	UtilPct   float64 // 0–100
	Engine    string  // busiest engine type, e.g. "3D", "Copy", "VideoEncode", "Compute_0"
	VRAMBytes uint64  // dedicated GPU memory in use; 0 if unknown
}
