package collect

import (
	"context"
	stdnet "net"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/windows"
)

// adapterListTTL is how long the adapter list is reused. Listing adapters
// (GetAdaptersAddresses) is by far the costliest part of reading traffic
// counters, while adapters rarely come and go; a new one shows up within this
// time, a removed one at once (its counter read fails and the list is redone).
const adapterListTTL = 30 * time.Second

// systemIOCounters reads per-adapter byte counters with GetIfEntry2 on a
// cached adapter list. It matches gopsutil's IOCounters on Windows (same
// adapters, same names, same counters) without listing adapters every call.
func systemIOCounters() func(context.Context, bool) ([]net.IOCountersStat, error) {
	c := &ifCounters{
		list:  stdnet.Interfaces,
		entry: func(row *windows.MibIfRow2) error { return windows.GetIfEntry2Ex(windows.MibIfEntryNormal, row) },
		now:   time.Now,
	}
	return c.read
}

type ifCounters struct {
	list  func() ([]stdnet.Interface, error)
	entry func(*windows.MibIfRow2) error
	now   func() time.Time

	mu       sync.Mutex
	ifaces   []stdnet.Interface
	listedAt time.Time
}

func (c *ifCounters) read(ctx context.Context, _ bool) ([]net.IOCountersStat, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ifaces == nil || c.now().Sub(c.listedAt) >= adapterListTTL {
		ifaces, err := c.list()
		if err != nil {
			return nil, err
		}
		c.ifaces, c.listedAt = ifaces, c.now()
	}
	out := make([]net.IOCountersStat, 0, len(c.ifaces))
	stale := false
	for _, ifi := range c.ifaces {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := windows.MibIfRow2{InterfaceIndex: uint32(ifi.Index)}
		if err := c.entry(&row); err != nil {
			// The adapter is gone (or was renumbered): skip it now and list
			// adapters again on the next call.
			stale = true
			continue
		}
		out = append(out, net.IOCountersStat{
			Name:        ifi.Name,
			BytesSent:   row.OutOctets,
			BytesRecv:   row.InOctets,
			PacketsSent: row.OutUcastPkts,
			PacketsRecv: row.InUcastPkts,
			Errin:       row.InErrors,
			Errout:      row.OutErrors,
			Dropin:      row.InDiscards,
			Dropout:     row.OutDiscards,
		})
	}
	if stale {
		c.ifaces = nil
	}
	return out, nil
}
