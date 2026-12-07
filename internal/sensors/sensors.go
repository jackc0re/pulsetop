// Package sensors reads temperatures from external sources that Windows
// doesn't expose to non-admin processes (LibreHardwareMonitor, later HWiNFO).
package sensors

import (
	"context"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// TempSource reads temperatures. Read must honour ctx (deadline/cancel) and
// return quickly when the source is unreachable.
type TempSource interface {
	// Name is the human-readable source name, e.g. "LibreHardwareMonitor".
	Name() string
	// Read returns the current temperatures. On error the caller shows
	// Temps{Source: Name(), Available: false}.
	Read(ctx context.Context) (metrics.Temps, error)
}
