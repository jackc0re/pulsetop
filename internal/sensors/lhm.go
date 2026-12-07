package sensors

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// DefaultLHMURL is LibreHardwareMonitor's default web-server endpoint.
// LHM runs as an elevated login task, so nothing listens on that port when it
// isn't running.
const DefaultLHMURL = "http://localhost:8085/data.json"

// lhmBodyLimit caps how much of the response is decoded into the sensor tree.
// A real capture is ~105 KB; the limit only guards against a runaway body.
const lhmBodyLimit = 4 << 20

// lhmTypeTemperature is the LHM sensor Type of temperature readings.
const lhmTypeTemperature = "Temperature"

// defaultLHMTimeout is used when NewLHM gets a non-positive timeout. A warm
// read of data.json takes ~5 ms on the target machine, but the first read
// after idle took ~225 ms (see PLAN.md).
const defaultLHMTimeout = time.Second

// LHM reads temperatures from LibreHardwareMonitor's local web server.
// The http.Client is created once and reused, so the keep-alive connection to
// the local server is reused across the ~1 s refresh loop.
type LHM struct {
	url    string
	client *http.Client
}

// NewLHM returns a LibreHardwareMonitor temperature source. url may be empty,
// in which case DefaultLHMURL is used. timeout bounds a whole read (connect,
// response and body); a non-positive value means defaultLHMTimeout.
func NewLHM(url string, timeout time.Duration) *LHM {
	if url == "" {
		url = DefaultLHMURL
	}
	if timeout <= 0 {
		timeout = defaultLHMTimeout
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        2,
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: timeout,
	}
	return &LHM{
		url:    url,
		client: &http.Client{Timeout: timeout, Transport: transport},
	}
}

// Name implements TempSource.
func (l *LHM) Name() string { return "LibreHardwareMonitor" }

// Read fetches data.json and extracts the CPU and GPU temperatures. It
// honours ctx (deadline/cancel) as well as the client timeout, and returns an
// error when the server is unreachable, answers non-200 or sends something
// that isn't an LHM sensor tree.
func (l *LHM) Read(ctx context.Context) (metrics.Temps, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := l.client.Do(req)
	if err != nil {
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Drain a little so the connection can go back to the pool.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: unexpected status %s", resp.Status)
	}

	temps, err := parseLHM(io.LimitReader(resp.Body, lhmBodyLimit))
	if err != nil {
		return metrics.Temps{}, err
	}
	return temps, nil
}

// lhmNode is the subset of an LHM sensor-tree node pulsetop needs. LHM sends
// more fields (id, Min, Max, ImageURL, RawValue, ...); the JSON decoder skips
// them, which keeps the ~105 KB decode cheap.
type lhmNode struct {
	Text     string    `json:"Text"`
	Value    string    `json:"Value"`
	SensorID string    `json:"SensorId"`
	Type     string    `json:"Type"`
	Children []lhmNode `json:"Children"`
}

// lhmCPUKind classifies a CPU temperature sensor by its display text.
type lhmCPUKind int

const (
	// cpuOther is a CPU temperature pulsetop doesn't show by default
	// (SoC, CCDs Max/Average, Intel per-core). It is only used as a
	// fallback headline when no main reading exists.
	cpuOther lhmCPUKind = iota
	// cpuMain is the headline reading: Tctl/Tdie on AMD, Package/Core Max on Intel.
	cpuMain
	// cpuCCD is an AMD CCDn (Tdie) reading.
	cpuCCD
)

// lhmCPUSensor is one matching CPU temperature sensor before ordering.
type lhmCPUSensor struct {
	id      string // LHM SensorId, used to dedupe the fallback headline
	index   int    // device index N from /amdcpu/N/ or /intelcpu/N/
	kind    lhmCPUKind
	ccd     int // CCD number, cpuCCD only
	label   string
	text    string // original LHM display text
	celsius float64
	order   int // tree order, for stable tie-breaking
}

// parseLHM decodes an LHM data.json sensor tree and picks the readings
// pulsetop shows. Valid JSON without any CPU temperature yields
// Available: true and an empty CPU list.
func parseLHM(r io.Reader) (metrics.Temps, error) {
	var root lhmNode
	if err := json.NewDecoder(r).Decode(&root); err != nil {
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: decode sensor tree: %w", err)
	}

	var (
		cpu   []lhmCPUSensor
		gpu   []metrics.TempReading
		order int
	)
	var visit func(n *lhmNode)
	visit = func(n *lhmNode) {
		if n.Type == lhmTypeTemperature {
			if celsius, ok := parseCelsius(n.Value); ok {
				if class, index, ok := splitSensorID(n.SensorID); ok {
					switch class {
					case "amdcpu", "intelcpu":
						order++
						cpu = append(cpu, newCPUSensor(class, index, n, celsius, order))
					case "gpu-nvidia", "gpu-amd", "gpu-intel":
						if hot, ok := hotSpotReading(index, n.Text, celsius); ok {
							gpu = append(gpu, hot)
						}
					}
				}
			}
		}
		for i := range n.Children {
			visit(&n.Children[i])
		}
	}
	visit(&root)

	sort.SliceStable(gpu, func(i, j int) bool { return gpu[i].Index < gpu[j].Index })

	return metrics.Temps{
		Available: true,
		CPU:       cpuReadings(cpu),
		GPU:       gpu,
	}, nil
}

// splitSensorID splits an LHM SensorId such as "/amdcpu/0/temperature/2" into
// its hardware class ("amdcpu") and device index (0).
func splitSensorID(id string) (class string, index int, ok bool) {
	if id == "" {
		return "", 0, false
	}
	parts := strings.Split(strings.TrimPrefix(id, "/"), "/")
	if len(parts) < 3 {
		return "", 0, false
	}
	index, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", 0, false
	}
	return parts[0], index, true
}

// newCPUSensor classifies a CPU temperature sensor by its vendor class and
// display text.
func newCPUSensor(class string, index int, n *lhmNode, celsius float64, order int) lhmCPUSensor {
	s := lhmCPUSensor{
		id:      n.SensorID,
		index:   index,
		kind:    cpuOther,
		label:   n.Text,
		text:    n.Text,
		celsius: celsius,
		order:   order,
	}
	switch class {
	case "amdcpu":
		switch {
		case n.Text == "Core (Tctl/Tdie)":
			s.kind, s.label = cpuMain, "Tctl"
		default:
			if ccd, ok := ccdNumber(n.Text); ok {
				s.kind, s.ccd, s.label = cpuCCD, ccd, "CCD"+strconv.Itoa(ccd)
			}
		}
	case "intelcpu":
		switch n.Text {
		case "CPU Package":
			s.kind, s.label = cpuMain, "Package"
		case "Core Max":
			s.kind, s.label = cpuMain, "Core Max"
		}
	}
	return s
}

// ccdNumber recognises AMD CCD readings such as "CCD1 (Tdie)" and returns 1.
func ccdNumber(text string) (int, bool) {
	const prefix = "CCD"
	if !strings.HasPrefix(text, prefix) {
		return 0, false
	}
	rest := text[len(prefix):]
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	if tail := strings.TrimSpace(rest[i:]); tail != "" && tail != "(Tdie)" {
		return 0, false
	}
	ccd, err := strconv.Atoi(rest[:i])
	if err != nil {
		return 0, false
	}
	return ccd, true
}

// hotSpotReading recognises the GPU hot-spot sensor NVML doesn't expose.
func hotSpotReading(index int, text string, celsius float64) (metrics.TempReading, bool) {
	if text != "GPU Hot Spot" {
		return metrics.TempReading{}, false
	}
	return metrics.TempReading{Label: "Hot Spot", Celsius: celsius, Index: index}, true
}

// cpuReadings orders the CPU temperatures for the UI: the main reading first
// (Tctl / Package), then the CCDs in numeric order. When no main reading is
// found, the first CPU temperature in tree order becomes the headline with its
// own LHM text as label.
func cpuReadings(sensors []lhmCPUSensor) []metrics.TempReading {
	if len(sensors) == 0 {
		return nil
	}

	var main, ccd []lhmCPUSensor
	for _, s := range sensors {
		switch s.kind {
		case cpuMain:
			main = append(main, s)
		case cpuCCD:
			ccd = append(ccd, s)
		}
	}
	sort.SliceStable(main, func(i, j int) bool {
		if main[i].index != main[j].index {
			return main[i].index < main[j].index
		}
		return main[i].order < main[j].order
	})
	sort.SliceStable(ccd, func(i, j int) bool {
		if ccd[i].index != ccd[j].index {
			return ccd[i].index < ccd[j].index
		}
		if ccd[i].ccd != ccd[j].ccd {
			return ccd[i].ccd < ccd[j].ccd
		}
		return ccd[i].order < ccd[j].order
	})

	ordered := make([]lhmCPUSensor, 0, len(main)+len(ccd))
	ordered = append(ordered, main...)
	ordered = append(ordered, ccd...)

	if len(main) == 0 {
		// No recognised headline sensor (e.g. an unknown CPU model): use
		// the first CPU temperature in tree order, labelled with its own
		// LHM text, so the panel still shows something meaningful.
		first := sensors[0]
		first.label = first.text
		rest := ordered[:0]
		for _, s := range ordered {
			if s.id != first.id {
				rest = append(rest, s)
			}
		}
		ordered = append([]lhmCPUSensor{first}, rest...)
	}

	out := make([]metrics.TempReading, 0, len(ordered))
	for _, s := range ordered {
		out = append(out, metrics.TempReading{Label: s.label, Celsius: s.celsius, Index: s.index})
	}
	return out
}

// parseCelsius reads the leading number of an LHM value such as "64.8 °C" and
// ignores the unit. Some locales use "," as the decimal separator, so
// "64,8 °C" parses too. Values without a leading number ("n/a") fail.
func parseCelsius(s string) (float64, bool) {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	sep := -1
	if i < len(s) && (s[i] == '.' || s[i] == ',') {
		sep = i
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	num := s[start:i]
	if sep >= 0 {
		num = s[start:sep] + "." + s[sep+1:i]
	}
	celsius, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, false
	}
	return celsius, true
}
