package collect

import (
	"context"
	"testing"
	"time"
)

type pacedFake struct{ fakeCPU }

func (*pacedFake) MinInterval() time.Duration { return time.Second }

func TestHubPacesSlowCollectors(t *testing.T) {
	fast, slow := &fakeCPU{}, &pacedFake{}
	h := NewHub(250*time.Millisecond, fast)
	if got := h.period(fast); got != 250*time.Millisecond {
		t.Errorf("unpaced period = %v, want the refresh interval", got)
	}
	if got := h.period(slow); got != time.Second {
		t.Errorf("paced period at 250ms = %v, want its 1s minimum", got)
	}
	h.SetInterval(2 * time.Second)
	if got := h.period(slow); got != 2*time.Second {
		t.Errorf("paced period at 2s = %v, want the slower refresh interval", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h2 := NewHub(20*time.Millisecond, fast, slow)
	h2.Run(ctx)
	time.Sleep(300 * time.Millisecond)
	cancel()
	if f, s := fast.n.Load(), slow.n.Load(); s != 1 || f < 5 {
		t.Errorf("in 300ms: fast collector ran %d times, paced (1s) ran %d, want many and 1", f, s)
	}
}

func TestPacedCollectors(t *testing.T) {
	for _, c := range []Collector{NewDisk(), &Temps{}, NewProcs()} {
		p, ok := c.(Paced)
		if !ok || p.MinInterval() < time.Second {
			t.Errorf("%s should be paced at >= 1s", c.Name())
		}
	}
}
