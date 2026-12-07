// Package deps pins the third-party modules the parallel tasks need, so go.mod
// and go.sum stay stable while several workers build at once. Task 5 deletes
// this package and runs `go mod tidy` once every package imports what it uses.
package deps

import (
	_ "charm.land/bubbletea/v2"
	_ "charm.land/lipgloss/v2"
	_ "github.com/shirou/gopsutil/v4/cpu"
	_ "github.com/shirou/gopsutil/v4/disk"
	_ "github.com/shirou/gopsutil/v4/mem"
	_ "github.com/shirou/gopsutil/v4/net"
	_ "golang.org/x/sys/windows"
)
