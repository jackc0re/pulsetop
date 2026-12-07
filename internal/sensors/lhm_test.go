package sensors

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// newLHMServer starts a test server that answers every request with body and
// returns an LHM source pointed at it.
func newLHMServer(t *testing.T, body string) *LHM {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewLHM(srv.URL, time.Second)
}

// readTemps reads with a bounded context so a test can never hang.
func readTemps(t *testing.T, l *LHM) (metrics.Temps, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return l.Read(ctx)
}

func TestLHMName(t *testing.T) {
	if got := NewLHM("", 0).Name(); got != "LibreHardwareMonitor" {
		t.Fatalf("Name() = %q, want %q", got, "LibreHardwareMonitor")
	}
}

func TestNewLHMDefaults(t *testing.T) {
	l := NewLHM("", 0)
	if l.url != DefaultLHMURL {
		t.Errorf("url = %q, want %q", l.url, DefaultLHMURL)
	}
	if l.client.Timeout != defaultLHMTimeout {
		t.Errorf("timeout = %v, want %v", l.client.Timeout, defaultLHMTimeout)
	}

	l = NewLHM("http://127.0.0.1:1234/data.json", 250*time.Millisecond)
	if l.url != "http://127.0.0.1:1234/data.json" {
		t.Errorf("url = %q, want the explicit URL", l.url)
	}
	if l.client.Timeout != 250*time.Millisecond {
		t.Errorf("timeout = %v, want 250ms", l.client.Timeout)
	}
}

func TestLHMFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "lhm-data.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	l := newLHMServer(t, string(data))

	temps, err := readTemps(t, l)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !temps.Available {
		t.Fatal("Available = false, want true")
	}
	if temps.Source != "" {
		t.Errorf("Source = %q, want empty (set by the collect adapter)", temps.Source)
	}

	wantCPU := []metrics.TempReading{
		{Label: "Tctl", Celsius: 64.8, Index: 0},
		{Label: "CCD1", Celsius: 56.0, Index: 0},
		{Label: "CCD2", Celsius: 47.8, Index: 0},
	}
	if !reflect.DeepEqual(temps.CPU, wantCPU) {
		t.Errorf("CPU = %+v, want %+v", temps.CPU, wantCPU)
	}

	wantGPU := []metrics.TempReading{
		{Label: "Hot Spot", Celsius: 64.8, Index: 0},
	}
	if !reflect.DeepEqual(temps.GPU, wantGPU) {
		t.Errorf("GPU = %+v, want %+v", temps.GPU, wantGPU)
	}
}

// lhmTree wraps temperature sensors in the same nesting LHM uses.
func lhmTree(sensors string) string {
	return `{"Text":"Sensor","Children":[{"Text":"PC","Children":[` +
		`{"Text":"Board","Children":[{"Text":"Temps","Children":[` + sensors + `]}]}` +
		`]}]}`
}

func TestLHMInlineTrees(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantCPU []metrics.TempReading
		wantGPU []metrics.TempReading
	}{
		{
			name: "intel package and core max, comma decimal, per-core skipped",
			body: lhmTree(
				`{"Text":"CPU Package","Value":"55.0 °C","SensorId":"/intelcpu/0/temperature/0","Type":"Temperature"},` +
					`{"Text":"Core Max","Value":"54,5 °C","SensorId":"/intelcpu/0/temperature/3","Type":"Temperature"},` +
					`{"Text":"Core #1","Value":"50.0 °C","SensorId":"/intelcpu/0/temperature/4","Type":"Temperature"},` +
					`{"Text":"CPU Core #1","Value":"71.0 °C","SensorId":"/intelcpu/0/temperature/10","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Package", Celsius: 55.0, Index: 0},
				{Label: "Core Max", Celsius: 54.5, Index: 0},
			},
		},
		{
			name: "amd ccds sorted numerically with soC and aggregates skipped",
			body: lhmTree(
				`{"Text":"CCD2 (Tdie)","Value":"47.8 °C","SensorId":"/amdcpu/0/temperature/5","Type":"Temperature"},` +
					`{"Text":"SoC","Value":"34.4 °C","SensorId":"/amdcpu/0/temperature/3","Type":"Temperature"},` +
					`{"Text":"Core (Tctl/Tdie)","Value":"64.8 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"},` +
					`{"Text":"CCDs Max (Tdie)","Value":"56.0 °C","SensorId":"/amdcpu/0/temperature/6","Type":"Temperature"},` +
					`{"Text":"CCDs Average (Tdie)","Value":"51.9 °C","SensorId":"/amdcpu/0/temperature/7","Type":"Temperature"},` +
					`{"Text":"CCD1 (Tdie)","Value":"56.0 °C","SensorId":"/amdcpu/0/temperature/4","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 64.8, Index: 0},
				{Label: "CCD1", Celsius: 56.0, Index: 0},
				{Label: "CCD2", Celsius: 47.8, Index: 0},
			},
		},
		{
			name: "cpu device index is kept",
			body: lhmTree(
				`{"Text":"Core (Tctl/Tdie)","Value":"70.0 °C","SensorId":"/amdcpu/1/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 70.0, Index: 1},
			},
		},
		{
			name: "renamed amd tctl is found by sensor id",
			body: lhmTree(
				`{"Text":"CPU Temp","Value":"64.8 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 64.8, Index: 0},
			},
		},
		{
			name: "renamed ccd text is not matched, renamed tctl still is",
			body: lhmTree(
				`{"Text":"My CCD","Value":"56.0 °C","SensorId":"/amdcpu/0/temperature/4","Type":"Temperature"},` +
					`{"Text":"CPU Temp","Value":"64.8 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 64.8, Index: 0},
			},
		},
		{
			name: "unparseable and non-temperature sensors are skipped",
			body: lhmTree(
				`{"Text":"Core (Tctl/Tdie)","Value":"n/a","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"},` +
					`{"Text":"CCD1 (Tdie)","Value":" °C","SensorId":"/amdcpu/0/temperature/4","Type":"Temperature"},` +
					`{"Text":"CCD2 (Tdie)","Value":"47,8 °C","SensorId":"/amdcpu/0/temperature/5","Type":"Temperature"},` +
					`{"Text":"Cores","Value":"48.0 %","SensorId":"/amdcpu/0/load/0","Type":"Load"}`),
			wantCPU: []metrics.TempReading{
				// No main reading parses, so CCD2 (the first parseable
				// sensor in tree order) becomes the headline with its own
				// text; CCD1's value doesn't parse and is skipped.
				{Label: "CCD2 (Tdie)", Celsius: 47.8, Index: 0},
			},
		},
		{
			name: "fahrenheit display value prefers the raw celsius value",
			body: lhmTree(
				`{"Text":"Core (Tctl/Tdie)","Value":"149.0 °F","RawValue":"65.0 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 65, Index: 0},
			},
		},
		{
			name: "fahrenheit display value without raw value is converted",
			body: lhmTree(
				`{"Text":"Core (Tctl/Tdie)","Value":"149.0 °F","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 65, Index: 0},
			},
		},
		{
			name: "fahrenheit raw value is converted too",
			body: lhmTree(
				`{"Text":"Core (Tctl/Tdie)","Value":"65.0 °C","RawValue":"149.0 °F","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`),
			wantCPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 65, Index: 0},
			},
		},
		{
			name: "gpu hot spot only, core temp ignored",
			body: lhmTree(
				`{"Text":"GPU Core","Value":"54.0 °C","SensorId":"/gpu-nvidia/0/temperature/0","Type":"Temperature"},` +
					`{"Text":"GPU Hot Spot","Value":"64.8 °C","SensorId":"/gpu-nvidia/0/temperature/2","Type":"Temperature"}`),
			wantGPU: []metrics.TempReading{
				{Label: "Hot Spot", Celsius: 64.8, Index: 0},
			},
		},
		{
			name: "renamed nvidia hot spot is found by sensor id",
			body: lhmTree(
				`{"Text":"Junction","Value":"54.0 °C","SensorId":"/gpu-nvidia/0/temperature/0","Type":"Temperature"},` +
					`{"Text":"Junction","Value":"64.8 °C","SensorId":"/gpu-nvidia/0/temperature/2","Type":"Temperature"}`),
			wantGPU: []metrics.TempReading{
				{Label: "Hot Spot", Celsius: 64.8, Index: 0},
			},
		},
		{
			name: "amd and intel gpu hot spots are ignored",
			body: lhmTree(
				`{"Text":"GPU Hot Spot","Value":"71,5 °C","SensorId":"/gpu-amd/1/temperature/3","Type":"Temperature"},` +
					`{"Text":"GPU Hot Spot","Value":"62.0 °C","SensorId":"/gpu-intel/0/temperature/3","Type":"Temperature"}`),
		},
		{
			name: "valid json without cpu temperature is still available",
			body: lhmTree(`{"Text":"System","Value":"34.0 °C","SensorId":"/lpc/nct6797d/0/temperature/2","Type":"Temperature"}`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			temps, err := readTemps(t, newLHMServer(t, tt.body))
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !temps.Available {
				t.Fatal("Available = false, want true")
			}
			if !reflect.DeepEqual(temps.CPU, tt.wantCPU) {
				t.Errorf("CPU = %+v, want %+v", temps.CPU, tt.wantCPU)
			}
			if !reflect.DeepEqual(temps.GPU, tt.wantGPU) {
				t.Errorf("GPU = %+v, want %+v", temps.GPU, tt.wantGPU)
			}
		})
	}
}

func TestLHMNoMainReadingFallsBack(t *testing.T) {
	body := lhmTree(
		`{"Text":"SoC","Value":"34.4 °C","SensorId":"/amdcpu/0/temperature/3","Type":"Temperature"},` +
			`{"Text":"CCD1 (Tdie)","Value":"56.0 °C","SensorId":"/amdcpu/0/temperature/4","Type":"Temperature"}`)
	temps, err := readTemps(t, newLHMServer(t, body))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	want := []metrics.TempReading{
		{Label: "SoC", Celsius: 34.4, Index: 0},
		{Label: "CCD1", Celsius: 56.0, Index: 0},
	}
	if !reflect.DeepEqual(temps.CPU, want) {
		t.Fatalf("CPU = %+v, want %+v", temps.CPU, want)
	}
}

func TestLHMRejectsNonSensorTree(t *testing.T) {
	for _, body := range []string{`{"status":"ok"}`, `{}`, `null`} {
		temps, err := readTemps(t, newLHMServer(t, body))
		if err == nil {
			t.Errorf("body %q: Read returned %+v, want an error", body, temps)
			continue
		}
		if !errors.Is(err, errNotLHMTree) {
			t.Errorf("body %q: error = %v, want errNotLHMTree", body, err)
		}
	}
}

func TestLHMStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := readTemps(t, NewLHM(srv.URL, time.Second))
	if err == nil {
		t.Fatal("Read: got nil error for HTTP 500")
	}
}

func TestLHMInvalidJSON(t *testing.T) {
	temps, err := readTemps(t, newLHMServer(t, "<html>not json</html>"))
	if err == nil {
		t.Fatal("Read: got nil error for an invalid body")
	}
	if errors.Is(err, errNotLHMTree) {
		t.Fatalf("Read error = %v, want a decode error", err)
	}
	_ = temps
}

func TestLHMHonoursContextDeadline(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	// Client timeout is generous; only the context deadline can end this read.
	l := NewLHM(srv.URL, 10*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := l.Read(ctx)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Read: got nil error for an expired context")
	}
	if elapsed > time.Second {
		t.Fatalf("Read took %v with a 50ms context deadline", elapsed)
	}
}

func TestLHMClientTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	l := NewLHM(srv.URL, 50*time.Millisecond)
	start := time.Now()
	_, err := l.Read(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Read: got nil error for a hung server")
	}
	if elapsed > time.Second {
		t.Fatalf("Read took %v with a 50ms client timeout", elapsed)
	}
}

func TestLHMUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	start := time.Now()
	_, err := NewLHM(url, 500*time.Millisecond).Read(context.Background())
	if err == nil {
		t.Fatal("Read: got nil error for a closed server")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Read took %v against a closed server", elapsed)
	}
}

func TestParseCelsius(t *testing.T) {
	tests := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"64.8 °C", 64.8, true},
		{"64,8 °C", 64.8, true},
		{" 56.0 °C", 56.0, true},
		{"0.0 °C", 0, true},
		{"-12.5 °C", -12.5, true},
		{",5 °C", 0.5, true},
		{"64.8", 64.8, true},
		// LHM's Fahrenheit display unit.
		{"149.0 °F", 65, true},
		{"149,0 °F", 65, true},
		{"32.0 °F", 0, true},
		{"212.0 °F", 100, true},
		{"149.0 F", 65, true},
		{"n/a", 0, false},
		{"", 0, false},
		{" °C", 0, false},
		{"64.8.1 °C", 64.8, true},
	}
	for _, tt := range tests {
		got, ok := parseCelsius(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("parseCelsius(%q) = (%v, %v), want (%v, %v)", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestCCDNumber(t *testing.T) {
	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"CCD1 (Tdie)", 1, true},
		{"CCD2 (Tdie)", 2, true},
		{"CCD12 (Tdie)", 12, true},
		{"CCD1", 1, true},
		{"CCDs Max (Tdie)", 0, false},
		{"CCDs Average (Tdie)", 0, false},
		{"SoC", 0, false},
		{"Core (Tctl/Tdie)", 0, false},
	}
	for _, tt := range tests {
		got, ok := ccdNumber(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("ccdNumber(%q) = (%v, %v), want (%v, %v)", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

// connRecorder collects the client address of each request a test server sees.
type connRecorder struct {
	mu    sync.Mutex
	conns []string
}

func (r *connRecorder) record(addr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.conns = append(r.conns, addr)
}

func (r *connRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.conns...)
}

// TestLHMClientReused checks that consecutive reads share one client (and
// therefore one keep-alive connection) instead of dialling every time. The body
// carries trailing bytes past the JSON value, which only works when Read drains
// the rest of the body before closing it.
func TestLHMClientReused(t *testing.T) {
	body := lhmTree(`{"Text":"Core (Tctl/Tdie)","Value":"64.8 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`) +
		strings.Repeat(" ", 16<<10)

	var rec connRecorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r.RemoteAddr)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	l := NewLHM(srv.URL, time.Second)
	for i := 0; i < 3; i++ {
		if _, err := readTemps(t, l); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
	}
	conns := rec.all()
	if len(conns) != 3 {
		t.Fatalf("requests = %d, want 3", len(conns))
	}
	for _, addr := range conns[1:] {
		if addr != conns[0] {
			t.Fatalf("connections = %v, want one reused connection", conns)
		}
	}
}

// roundTripFunc adapts a function to http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// cancelAtEOF cancels a context once the reader is exhausted, i.e. after the
// whole sensor tree has been delivered but before Read returned.
type cancelAtEOF struct {
	r      io.Reader
	cancel context.CancelFunc
}

func (b *cancelAtEOF) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil {
		b.cancel()
	}
	return n, err
}

func TestLHMReadReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	l := NewLHM("http://127.0.0.1:1/data.json", time.Second)
	body := lhmTree(`{"Text":"Core (Tctl/Tdie)","Value":"64.8 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature"}`)
	l.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(&cancelAtEOF{r: strings.NewReader(body), cancel: cancel}),
		}, nil
	})

	temps, err := l.Read(ctx)
	if err == nil {
		t.Fatalf("Read: got %+v and nil error after ctx cancellation", temps)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Read error = %v, want context.Canceled", err)
	}
}
