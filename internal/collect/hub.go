package collect

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// MaxCollectTimeout caps how long one Collect call may take.
const MaxCollectTimeout = time.Second

// Hub runs every collector on its own ticker and merges the results into one
// immutable Snapshot that the UI reads with Latest.
type Hub struct {
	collectors []Collector
	interval   atomic.Int64 // time.Duration
	reset      []chan struct{}

	mu     sync.RWMutex
	latest metrics.Snapshot

	notify chan struct{}
}

// NewHub returns a hub sampling every interval.
func NewHub(interval time.Duration, cs ...Collector) *Hub {
	h := &Hub{
		collectors: cs,
		notify:     make(chan struct{}, 1),
		latest:     metrics.Snapshot{Errors: map[string]string{}},
	}
	h.interval.Store(int64(interval))
	for range cs {
		h.reset = append(h.reset, make(chan struct{}, 1))
	}
	return h
}

// Interval is the current sampling interval.
func (h *Hub) Interval() time.Duration { return time.Duration(h.interval.Load()) }

// SetInterval changes the sampling interval of every collector.
func (h *Hub) SetInterval(d time.Duration) {
	h.interval.Store(int64(d))
	for _, c := range h.reset {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// Latest returns the newest merged snapshot. Treat it as read-only.
func (h *Hub) Latest() metrics.Snapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.latest
}

// Updated receives a value (coalesced) whenever a collector result was merged.
func (h *Hub) Updated() <-chan struct{} { return h.notify }

// Run samples every collector once immediately, then on each tick, until ctx
// is done. It returns at once; collectors run in background goroutines.
// Collectors implementing Closer are closed when ctx is done.
func (h *Hub) Run(ctx context.Context) {
	for i, c := range h.collectors {
		go h.loop(ctx, c, h.reset[i])
	}
}

func (h *Hub) loop(ctx context.Context, c Collector, reset <-chan struct{}) {
	if cl, ok := c.(Closer); ok {
		defer cl.Close()
	}
	t := time.NewTicker(h.period(c))
	defer t.Stop()
	for {
		h.sample(ctx, c)
		select {
		case <-ctx.Done():
			return
		case <-reset:
			t.Reset(h.period(c))
		case <-t.C:
		}
	}
}

// period is how often c is sampled: the refresh interval, or the collector's
// own minimum when it is Paced and slower.
func (h *Hub) period(c Collector) time.Duration {
	d := h.Interval()
	if p, ok := c.(Paced); ok {
		d = max(d, p.MinInterval())
	}
	return d
}

func (h *Hub) sample(ctx context.Context, c Collector) {
	timeout := min(h.period(c), MaxCollectTimeout)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	var part metrics.Snapshot
	err := c.Collect(cctx, &part)
	cancel()
	if ctx.Err() != nil {
		return
	}

	h.mu.Lock()
	next := h.latest
	next.Time = time.Now()
	next.Errors = make(map[string]string, len(h.latest.Errors)+1)
	for k, v := range h.latest.Errors {
		next.Errors[k] = v
	}
	if err != nil {
		next.Errors[c.Name()] = err.Error()
	} else {
		delete(next.Errors, c.Name())
		metrics.CopyFields(&next, &part, c.Fields())
	}
	h.latest = next
	h.mu.Unlock()

	select {
	case h.notify <- struct{}{}:
	default:
	}
}
