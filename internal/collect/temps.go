package collect

import (
	"context"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/sensors"
)

// Temps adapts a sensors.TempSource to a Collector. When the source fails,
// it reports Temps{Available: false} rather than an error, so the UI shows
// "n/a" and a hint instead of stale values.
type Temps struct {
	Src sensors.TempSource
}

func (t *Temps) Name() string          { return "temps" }
func (t *Temps) Fields() metrics.Field { return metrics.FieldTemps }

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
