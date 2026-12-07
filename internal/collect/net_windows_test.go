package collect

import (
	"context"
	"errors"
	stdnet "net"
	"os"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/windows"
)

func TestIfCountersCachesAdapterList(t *testing.T) {
	now := time.Unix(0, 0)
	lists := 0
	gone, renamed := map[int]bool{}, map[int]bool{}
	c := &ifCounters{
		list: func() ([]stdnet.Interface, error) {
			lists++
			return []stdnet.Interface{{Index: 1, Name: "Ethernet"}, {Index: 2, Name: "Wi-Fi"}}, nil
		},
		entry: func(row *windows.MibIfRow2) error {
			if gone[int(row.InterfaceIndex)] {
				return errors.New("gone")
			}
			row.InOctets, row.OutOctets = uint64(row.InterfaceIndex)*100, uint64(row.InterfaceIndex)*10
			name := map[uint32]string{1: "Ethernet", 2: "Wi-Fi"}[row.InterfaceIndex]
			if renamed[int(row.InterfaceIndex)] {
				name = "Tailscale"
			}
			alias, _ := windows.UTF16FromString(name)
			copy(row.Alias[:], alias)
			return nil
		},
		now: func() time.Time { return now },
	}
	read := func() []net.IOCountersStat {
		t.Helper()
		got, err := c.read(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); len(got) != 2 || got[0].Name != "Ethernet" || got[1].BytesRecv != 200 || got[1].BytesSent != 20 {
		t.Fatalf("first read = %+v", got)
	}
	read()
	now = now.Add(adapterListTTL - time.Second)
	read()
	if lists != 1 {
		t.Fatalf("adapters listed %d times within the TTL, want 1", lists)
	}
	now = now.Add(2 * time.Second)
	read()
	if lists != 2 {
		t.Fatalf("adapters listed %d times after the TTL, want 2", lists)
	}
	gone[2] = true
	if got := read(); len(got) != 1 || got[0].Name != "Ethernet" {
		t.Fatalf("read with a vanished adapter = %+v, want only Ethernet", got)
	}
	gone[2] = false
	read()
	if lists != 3 {
		t.Fatalf("a vanished adapter must force a new listing; listed %d times, want 3", lists)
	}
	renamed[2] = true // index 2 now belongs to another adapter
	if got := read(); len(got) != 1 || got[0].Name != "Ethernet" {
		t.Fatalf("read with a reused index = %+v, want the reused row skipped", got)
	}
}

// The cached reader reports the same adapters as gopsutil.
func TestLiveIfCountersMatchGopsutil(t *testing.T) {
	if os.Getenv("PULSETOP_LIVE") == "" {
		t.Skip("set PULSETOP_LIVE=1")
	}
	ours, err := systemIOCounters()(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := net.IOCountersWithContext(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ours) != len(theirs) {
		t.Fatalf("%d adapters, gopsutil has %d", len(ours), len(theirs))
	}
	for i := range ours {
		if ours[i].Name != theirs[i].Name || ours[i].BytesRecv > theirs[i].BytesRecv {
			t.Errorf("adapter %d: ours %s rx %d, gopsutil %s rx %d", i, ours[i].Name, ours[i].BytesRecv, theirs[i].Name, theirs[i].BytesRecv)
		}
	}
	t.Logf("%d adapters match, e.g. %s", len(ours), ours[0].Name)
}
