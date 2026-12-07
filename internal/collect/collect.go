// Package collect samples system metrics. Each Collector runs in its own
// goroutine (see Hub), so a slow source never delays the others or the UI.
package collect

import (
	"context"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// Collector samples one source.
type Collector interface {
	// Name identifies the collector in Snapshot.Errors, e.g. "cpu".
	Name() string
	// Fields lists the Snapshot fields this collector owns.
	Fields() metrics.Field
	// Collect samples the source and writes only its own Fields into s.
	// s is a scratch Snapshot owned by the caller; slices written into it must
	// be freshly allocated (they are published as-is and never copied).
	// Collect is called from a single goroutine, never concurrently with
	// itself, so a collector may keep state (previous counters) without locks.
	// It must honour ctx's deadline.
	Collect(ctx context.Context, s *metrics.Snapshot) error
}

// Paced is implemented by collectors whose source changes slower than the
// refresh rate (free disk space, a sensor service that updates once a second).
// The hub samples them at most every MinInterval, so a fast refresh does not
// pay for re-reading values that cannot have changed.
type Paced interface {
	MinInterval() time.Duration
}

// Closer is implemented by collectors that hold resources (e.g. a loaded DLL).
type Closer interface {
	Close() error
}
