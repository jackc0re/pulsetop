package collect

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

type fakeCPU struct{ n atomic.Int32 }

func (f *fakeCPU) Name() string          { return "cpu" }
func (f *fakeCPU) Fields() metrics.Field { return metrics.FieldCPU }
func (f *fakeCPU) Collect(ctx context.Context, s *metrics.Snapshot) error {
	n := f.n.Add(1)
	s.CPU.TotalPct = float64(n)
	s.Mem.Total = 999 // not owned: must not be merged
	return nil
}

type failing struct{}

func (failing) Name() string          { return "gpu" }
func (failing) Fields() metrics.Field { return metrics.FieldGPUs }
func (failing) Collect(context.Context, *metrics.Snapshot) error {
	return errors.New("no nvml")
}

func TestHubMergesOwnedFieldsAndErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := NewHub(10*time.Millisecond, &fakeCPU{}, failing{})
	h.Run(ctx)

	deadline := time.After(2 * time.Second)
	for {
		s := h.Latest()
		if s.CPU.TotalPct >= 2 && s.Errors["gpu"] != "" {
			if s.Mem.Total != 0 {
				t.Fatalf("hub merged a field the collector doesn't own: %+v", s.Mem)
			}
			return
		}
		select {
		case <-deadline:
			t.Fatalf("no merged snapshot: %+v", s)
		case <-h.Updated():
		}
	}
}
