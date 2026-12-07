package metrics

// Field names a part of a Snapshot. A collector declares which fields it
// owns, and the hub copies exactly those fields when merging its result.
type Field uint8

const (
	FieldCPU Field = 1 << iota
	FieldGPUs
	FieldMem
	FieldNet
	FieldDisks
	FieldTemps
	FieldDiskIO
	FieldProcs
)

// CopyFields copies the fields named in f from src into dst.
func CopyFields(dst *Snapshot, src *Snapshot, f Field) {
	if f&FieldCPU != 0 {
		dst.CPU = src.CPU
	}
	if f&FieldGPUs != 0 {
		dst.GPUs = src.GPUs
	}
	if f&FieldMem != 0 {
		dst.Mem = src.Mem
	}
	if f&FieldNet != 0 {
		dst.Net = src.Net
	}
	if f&FieldDisks != 0 {
		dst.Disks = src.Disks
	}
	if f&FieldTemps != 0 {
		dst.Temps = src.Temps
	}
	if f&FieldDiskIO != 0 {
		dst.DiskIO = src.DiskIO
	}
	if f&FieldProcs != 0 {
		dst.Procs = src.Procs
	}
}
