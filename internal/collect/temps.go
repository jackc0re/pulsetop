package collect

import (
	"context"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/sensors"
)

// Temps adapts a sensors.TempSource to a Collector. When the source fails,
// it reports Temps{Available: false} rather than an error, so the UI shows
// "n/a" and a hint instead of stale values.
type Temps struct {
	Src sensors.TempSource
}

func (t *Temps) Name() string { return "temps" }

// MinInterval: LibreHardwareMonitor refreshes its sensors once a second, so
// reading (and decoding ~100 KB of JSON) more often only repeats values.
func (t *Temps) MinInterval() time.Duration { return time.Second }
func (t *Temps) Fields() metrics.Field      { return metrics.FieldTemps }

func (t *Temps) Collect(ctx context.Context, s *metrics.Snapshot) error {
	temps, err := t.Src.Read(ctx)
	if err != nil {
		s.Temps = metrics.Temps{Source: t.Src.Name(), Available: false}
		return nil
	}
	temps.Source = t.Src.Name()
	s.Temps = temps
	return nil
}
