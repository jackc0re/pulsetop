package sensors

import (
	"context"
	"encoding/json"
	"errors"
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

// lhmDrainLimit caps the leftover-body drain that lets the keep-alive
// connection go back to the pool. The JSON decoder stops at the closing brace,
// so usually only a few bytes are left.
const lhmDrainLimit = 64 << 10

// lhmTypeTemperature is the LHM sensor Type of temperature readings.
const lhmTypeTemperature = "Temperature"

// Fixed LHM sensor numbers pulsetop keys on. Users can rename sensors in LHM's
// UI, so the SensorId is the reliable selector and the display text is only the
// fallback (and the selector for readings whose sensor number shifts around,
// like the AMD CCDs).
const (
	// amdTctlSensorNumber is /amdcpu/N/temperature/2, "Core (Tctl/Tdie)".
	amdTctlSensorNumber = 2
	// nvidiaHotSpotSensorNumber is /gpu-nvidia/N/temperature/2, "GPU Hot Spot".
	nvidiaHotSpotSensorNumber = 2
)

// defaultLHMTimeout is used when NewLHM gets a non-positive timeout. A warm
// read of data.json takes ~5 ms on the target machine, but the first read
// after idle took ~225 ms (see PLAN.md).
const defaultLHMTimeout = time.Second

// errNotLHMTree reports a valid JSON response that isn't an LHM sensor tree
// (no SensorId anywhere), e.g. some other service answering on the port.
var errNotLHMTree = errors.New("librehardwaremonitor: not a LibreHardwareMonitor sensor tree")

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
// error when the server is unreachable, answers non-200, sends something that
// isn't an LHM sensor tree, or when ctx is cancelled before the result is
// returned.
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
		// Bounded drain so the connection can go back to the pool.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, lhmDrainLimit))
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: unexpected status %s", resp.Status)
	}

	temps, err := parseLHM(io.LimitReader(resp.Body, lhmBodyLimit))
	// Drain what the decoder left behind (also on decode errors) so the
	// keep-alive connection is reused instead of dropped.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, lhmDrainLimit))
	if err != nil {
		return metrics.Temps{}, err
	}
	// A cancelled read must not look like a fresh one to the caller.
	if err := ctx.Err(); err != nil {
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: %w", err)
	}
	return temps, nil
}

// lhmNode is the subset of an LHM sensor-tree node pulsetop needs. LHM sends
// more fields (id, Min, Max, ImageURL, ...); the JSON decoder skips them, which
// keeps the ~105 KB decode cheap.
type lhmNode struct {
	Text     string    `json:"Text"`
	Value    string    `json:"Value"`
	RawValue string    `json:"RawValue"`
	SensorID string    `json:"SensorId"`
	Type     string    `json:"Type"`
	Children []lhmNode `json:"Children"`
}

// lhmID is a parsed LHM SensorId such as "/amdcpu/0/temperature/2".
type lhmID struct {
	class  string // hardware class: "amdcpu", "intelcpu", "gpu-nvidia", ...
	index  int    // device index N from /class/N/
	number int    // last component (sensor number), -1 when absent or not numeric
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
// Available: true and an empty CPU list; valid JSON without a single SensorId
// is rejected with errNotLHMTree.
func parseLHM(r io.Reader) (metrics.Temps, error) {
	var root lhmNode
	if err := json.NewDecoder(r).Decode(&root); err != nil {
		return metrics.Temps{}, fmt.Errorf("librehardwaremonitor: decode sensor tree: %w", err)
	}

	var (
		cpu     []lhmCPUSensor
		gpu     []metrics.TempReading
		order   int
		sensors int // sensor nodes seen, i.e. nodes carrying a SensorId
	)
	var visit func(n *lhmNode)
	visit = func(n *lhmNode) {
		if n.SensorID != "" {
			sensors++
		}
		if n.Type == lhmTypeTemperature {
			if celsius, ok := lhmCelsius(n); ok {
				if id, ok := splitSensorID(n.SensorID); ok {
					switch id.class {
					case "amdcpu", "intelcpu":
						order++
						cpu = append(cpu, newCPUSensor(id, n, celsius, order))
					case "gpu-nvidia":
						// NVIDIA only: the GPU panel is NVML-only, so
						// another vendor's hot spot at the same index would
						// be attached to the wrong card.
						if hot, ok := hotSpotReading(id, n.Text, celsius); ok {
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

	if sensors == 0 {
		return metrics.Temps{}, errNotLHMTree
	}

	sort.SliceStable(gpu, func(i, j int) bool { return gpu[i].Index < gpu[j].Index })

	return metrics.Temps{
		Available: true,
		CPU:       cpuReadings(cpu),
		GPU:       gpu,
	}, nil
}

// splitSensorID splits an LHM SensorId such as "/amdcpu/0/temperature/2" into
// its hardware class ("amdcpu"), device index (0) and sensor number (2).
func splitSensorID(id string) (lhmID, bool) {
	if id == "" {
		return lhmID{}, false
	}
	parts := strings.Split(strings.TrimPrefix(id, "/"), "/")
	if len(parts) < 3 {
		return lhmID{}, false
	}
	index, err := strconv.Atoi(parts[1])
	if err != nil {
		return lhmID{}, false
	}
	number := -1
	if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
		number = n
	}
	return lhmID{class: parts[0], index: index, number: number}, true
}

// newCPUSensor classifies a CPU temperature sensor by its SensorId and, as a
// fallback, its display text (users can rename sensors in LHM).
func newCPUSensor(id lhmID, n *lhmNode, celsius float64, order int) lhmCPUSensor {
	s := lhmCPUSensor{
		id:      n.SensorID,
		index:   id.index,
		kind:    cpuOther,
		label:   n.Text,
		text:    n.Text,
		celsius: celsius,
		order:   order,
	}
	switch id.class {
	case "amdcpu":
		switch {
		case n.Text == "Core (Tctl/Tdie)", id.number == amdTctlSensorNumber:
			// The Tctl/Tdie sensor always sits at /amdcpu/N/temperature/2,
			// so a renamed sensor is still the headline reading. The CCDs
			// are text-matched only: their sensor numbers shift with the
			// CCD count.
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

// hotSpotReading recognises the GPU hot-spot sensor NVML doesn't expose, by
// SensorId (/gpu-nvidia/N/temperature/2) or by its LHM text (in case the
// sensor numbering changes).
func hotSpotReading(id lhmID, text string, celsius float64) (metrics.TempReading, bool) {
	if text != "GPU Hot Spot" && id.number != nvidiaHotSpotSensorNumber {
		return metrics.TempReading{}, false
	}
	return metrics.TempReading{Label: "Hot Spot", Celsius: celsius, Index: id.index}, true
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

// lhmCelsius returns a sensor's temperature in Celsius. RawValue is the value
// in LHM's base unit (Celsius for temperatures) and Value is formatted in the
// user's display unit, which is Fahrenheit when LHM is set to it; prefer the
// raw value and fall back to the display value. Either string is converted
// when its unit says Fahrenheit, so a tree without RawValue still works.
func lhmCelsius(n *lhmNode) (float64, bool) {
	if celsius, ok := parseCelsius(n.RawValue); ok {
		return celsius, true
	}
	return parseCelsius(n.Value)
}

// parseCelsius reads the leading number of an LHM value such as "64.8 °C" and
// returns it in Celsius. Some locales use "," as the decimal separator, so
// "64,8 °C" parses too, and a Fahrenheit value ("149.0 °F", LHM's display unit
// when the user picked it) is converted. Values without a leading number
// ("n/a") fail.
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
	value, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, false
	}
	if isFahrenheit(s[i:]) {
		value = (value - 32) * 5 / 9
	}
	return value, true
}

// isFahrenheit reports whether the unit part of an LHM value is Fahrenheit.
// LHM writes "°F" but some locales/layouts may drop the degree sign.
func isFahrenheit(unit string) bool {
	unit = strings.TrimSpace(unit)
	return strings.Contains(unit, "°F") || strings.HasSuffix(unit, "F")
}
