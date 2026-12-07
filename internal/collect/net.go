package collect

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/net"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// Net samples per-adapter byte counters and derives rates from the delta
// between two samples divided by the real elapsed time (not the nominal
// ticker interval), so a late or skipped sample still reports a correct rate.
type Net struct {
	ioCounters func(ctx context.Context, pernic bool) ([]net.IOCountersStat, error)
	now        func() time.Time

	prev     map[string]netCounters
	prevAt   time.Time
	havePrev bool
	totals   map[string]netCounters
}

// netCounters is a raw byte-counter pair.
type netCounters struct{ rx, tx uint64 }

// NewNet returns a network collector.
func NewNet() *Net {
	return &Net{
		ioCounters: net.IOCountersWithContext,
		now:        time.Now,
		prev:       map[string]netCounters{},
		totals:     map[string]netCounters{},
	}
}

// Name identifies the collector in Snapshot.Errors.
func (n *Net) Name() string { return "net" }

// Fields lists the Snapshot fields this collector owns.
func (n *Net) Fields() metrics.Field { return metrics.FieldNet }

// Collect samples every adapter and writes metrics.Snapshot.Net.
func (n *Net) Collect(ctx context.Context, s *metrics.Snapshot) error {
	now := n.now()
	stats, err := n.ioCounters(ctx, true)
	if err != nil {
		return err
	}
	if n.totals == nil {
		n.totals = map[string]netCounters{}
	}

	elapsed := 0.0
	if n.havePrev {
		elapsed = now.Sub(n.prevAt).Seconds()
	}

	out := make([]metrics.NetIface, 0, len(stats))
	next := make(map[string]netCounters, len(stats))
	for _, st := range stats {
		// Loopback traffic is not real network use.
		if isLoopbackName(st.Name) || st.Name == "" {
			continue
		}
		if _, dup := next[st.Name]; dup {
			continue
		}
		cur := netCounters{rx: st.BytesRecv, tx: st.BytesSent}
		// The baseline is kept even for an adapter that has not carried a byte
		// yet (idle virtual adapter, NIC that is still coming up): it is hidden
		// from the result, but its first real traffic is then a proper delta
		// instead of being lost or reported as a bogus burst.
		next[st.Name] = cur
		if cur.rx == 0 && cur.tx == 0 {
			continue
		}

		tot := n.totals[st.Name]
		var rxBps, txBps float64
		if elapsed > 0 {
			if prev, ok := n.prev[st.Name]; ok {
				// A counter that went backwards was reset (adapter re-enabled,
				// driver wrap): report 0 for this sample and rebaseline, never
				// a negative rate or a bogus total.
				if d, ok := counterDelta(cur.rx, prev.rx); ok {
					tot.rx += d
					rxBps = float64(d) / elapsed
				}
				if d, ok := counterDelta(cur.tx, prev.tx); ok {
					tot.tx += d
					txBps = float64(d) / elapsed
				}
			}
		}
		n.totals[st.Name] = tot
		out = append(out, metrics.NetIface{
			Name:    st.Name,
			RxBps:   rxBps,
			TxBps:   txBps,
			RxTotal: tot.rx,
			TxTotal: tot.tx,
		})
	}

	n.prev = next
	n.prevAt = now
	n.havePrev = true

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	s.Net = out
	return nil
}

// counterDelta returns cur-prev and whether the counter moved forwards.
func counterDelta(cur, prev uint64) (uint64, bool) {
	if cur < prev {
		return 0, false
	}
	return cur - prev, true
}

// isLoopbackName reports whether an adapter name denotes a loopback device.
func isLoopbackName(name string) bool {
	return strings.Contains(strings.ToLower(name), "loopback")
}
