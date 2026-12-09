package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fake is a test's Nina: her JSON facility (as wasmplug's Lookup answers: a string unquoted, a number as its text,
// path# a count), the machine's answer or its refusal, its settings in memory, what it told her and logged.
type fake struct {
	answer  string // the host facility's answer to "temperature"
	refuse  string // its refusal ("" it answers)
	asked   int
	config  []byte
	told    []string // "action arg"
	logged  []string
	world   string // her world's refusal of home_event ("" it takes it)
	clock   time.Time
	setFail bool
	near    string // the near facility's answer
	nears   int    // how often it was asked
}

func (h *fake) QR(text string, out []byte) (int, error) {
	return copy(out, "data:image/png;base64,UVI="), nil
}

func (h *fake) Near(out []byte) (int, error) {
	h.nears++
	if h.near == "" {
		return copy(out, `{"sightings":[]}`), nil
	}
	return copy(out, h.near), nil
}

func (h *fake) JSON(doc []byte, path string, out []byte) (int, error) {
	d := json.NewDecoder(bytes.NewReader(doc))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return 0, err
	}
	cnt := strings.HasSuffix(path, "#")
	path = strings.TrimSuffix(strings.TrimSuffix(path, "#"), ".")
	if path != "" {
		for _, seg := range strings.Split(path, ".") {
			switch x := v.(type) {
			case map[string]any:
				var ok bool
				if v, ok = x[seg]; !ok {
					return 0, errors.New("json: no such value")
				}
			case []any:
				i, err := strconv.Atoi(seg)
				if err != nil || i < 0 || i >= len(x) {
					return 0, errors.New("json: no such value")
				}
				v = x[i]
			default:
				return 0, errors.New("json: no such value")
			}
		}
	}
	var b []byte
	switch x := v.(type) {
	case string:
		if cnt {
			return 0, errors.New("json: not an array or object")
		}
		b = []byte(x)
	case map[string]any:
		if cnt {
			b = []byte(strconv.Itoa(len(x)))
		}
	case []any:
		if cnt {
			b = []byte(strconv.Itoa(len(x)))
		}
	}
	if b == nil {
		if cnt {
			return 0, errors.New("json: not an array or object")
		}
		b, _ = json.Marshal(v)
	}
	if len(b) > len(out) {
		return 0, errors.New("json: needs " + strconv.Itoa(len(b)) + " bytes")
	}
	return copy(out, b), nil
}

func (h *fake) Machine(q string, out []byte) (int, error) {
	h.asked++
	if q != "temperature" {
		return 0, errors.New("host: it answers temperature")
	}
	if h.refuse != "" {
		return 0, errors.New(h.refuse)
	}
	return copy(out, h.answer), nil
}

func (h *fake) Tell(action string, arg []byte) error {
	if !json.Valid(arg) {
		return errors.New(action + ": its arg is not JSON: " + string(arg))
	}
	if action == "home_event" && h.world != "" {
		return errors.New(h.world)
	}
	h.told = append(h.told, action+" "+string(arg))
	return nil
}

func (h *fake) ConfigGet(out []byte) (int, error) { return copy(out, h.config), nil }

func (h *fake) ConfigSet(b []byte) error {
	if h.setFail {
		return errors.New("its settings were not kept")
	}
	if !json.Valid(b) {
		return errors.New("its settings are not JSON: " + string(b))
	}
	h.config = append([]byte(nil), b...)
	return nil
}

func (h *fake) Log(line string) { h.logged = append(h.logged, line) }

func (h *fake) Now() time.Time { return h.clock }

// events: what it told her world (home_event's args), in order, and forgets them (its card's states kept).
func (h *fake) events() []string {
	var e, rest []string
	for _, t := range h.told {
		if a, ok := strings.CutPrefix(t, "home_event "); ok {
			e = append(e, a)
		} else {
			rest = append(rest, t)
		}
	}
	h.told = rest
	return e
}

// lastState: its card's last state (plugin_event host_state's data).
func (h *fake) lastState(t *testing.T) map[string]any {
	t.Helper()
	for i := len(h.told) - 1; i >= 0; i-- {
		if a, ok := strings.CutPrefix(h.told[i], "plugin_event "); ok {
			var e struct {
				Kind string
				Data map[string]any
			}
			if err := json.Unmarshal([]byte(a), &e); err != nil || e.Kind != "host_state" {
				t.Fatalf("its event %s: %v", a, err)
			}
			return e.Data
		}
	}
	t.Fatal("no state on her screens")
	return nil
}

// A Pi's one zone, a PC's several (as nina-live's host facility answers: the warmest first).
const (
	pi = `{"celsius":61.2,"zones":[{"name":"cpu-thermal","celsius":61.2}]}`
	pc = `{"celsius":72.5,"zones":[{"name":"coretemp Package id 0","celsius":72.5},{"name":"acpitz","celsius":48},{"name":"nvme Composite","celsius":39.85}]}`
)

var t0 = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

func started(t *testing.T, h *fake) *Plugin {
	t.Helper()
	if h.clock.IsZero() {
		h.clock = t0
	}
	p := &Plugin{H: h}
	if h.config == nil { // supervised unless a test's settings say otherwise
		h.config = []byte(`{"supervise":true}`)
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	return p
}

// The facility's answer read: every zone, its name and its reading; the warmest chosen, whatever its place.
func TestItReadsTheMachinesZonesAndChoosesTheWarmest(t *testing.T) {
	h := &fake{answer: `{"celsius":72.5,"zones":[{"name":"acpitz","celsius":48},{"name":"coretemp Package id 0","celsius":72.5},{"name":"nvme Composite","celsius":39.85}]}`}
	p := started(t, h)
	p.Tick(t0)
	zs := p.Zones()
	if len(zs) != 3 || zs[0] != (Zone{"acpitz", 48}) || zs[2] != (Zone{"nvme Composite", 39.85}) {
		t.Fatalf("zones %+v", zs)
	}
	if z, ok := p.Reading(); !ok || z.Name != "coretemp Package id 0" || z.Celsius != 72.5 {
		t.Fatalf("chosen %+v %v", z, ok)
	}
	// an answer with no zones: its warmest alone, named the machine
	h.answer = `{"celsius":55}`
	p.Tick(t0.Add(time.Minute))
	if z, ok := p.Reading(); !ok || z != (Zone{"machine", 55}) {
		t.Fatalf("no zones: %+v %v", z, ok)
	}
}

// The person's zone, when the machine shows it (named in any case); a zone it no longer shows: the warmest, said
// once in her log.
func TestThePersonsZoneElseTheWarmest(t *testing.T) {
	h := &fake{answer: pc, config: []byte(`{"supervise":true,"limit":80,"every":30,"zone":"ACPItz"}`)}
	p := started(t, h)
	p.Tick(t0)
	if z, _ := p.Reading(); z.Name != "acpitz" {
		t.Fatalf("the person's zone: %+v", z)
	}
	h.answer = pi
	p.Tick(t0.Add(30 * time.Second))
	p.Tick(t0.Add(60 * time.Second))
	if z, _ := p.Reading(); z.Name != "cpu-thermal" {
		t.Fatalf("its zone gone: %+v", z)
	}
	if n := countLogs(h, "no sensor"); n != 1 {
		t.Fatalf("its zone gone said %d times: %q", n, h.logged)
	}
	if st := h.lastState(t); st["missing"] != "ACPItz" {
		t.Fatalf("its card does not say the zone is missing: %v", st)
	}
}

func countLogs(h *fake, part string) int {
	n := 0
	for _, l := range h.logged {
		if strings.Contains(l, part) {
			n++
		}
	}
	return n
}

// Exactly the home event her world takes: kind machine, the value with one decimal (a string), the zone's name, the
// limit (no time: she adds it).
func TestTheHomeEventIsExactlyHers(t *testing.T) {
	h := &fake{answer: pc}
	p := started(t, h)
	p.Tick(t0)
	ev := h.events()
	want := `{"event":{"kind":"machine","value":"72.5","ref":"coretemp Package id 0","limit":75,"stop":85}}`
	if len(ev) != 1 || ev[0] != want {
		t.Fatalf("told %q, want %s", ev, want)
	}
	h.answer = `{"celsius":64.06,"zones":[{"name":"cpu-thermal","celsius":64.06}]}`
	h.config = []byte(`{"supervise":true,"limit":72.5,"every":30,"zone":""}`)
	p = started(t, h)
	p.Tick(t0)
	if ev := h.events(); len(ev) != 1 || ev[0] != `{"event":{"kind":"machine","value":"64.1","ref":"cpu-thermal","limit":72.5,"stop":85}}` {
		t.Fatalf("told %q", ev)
	}
	// a name with a quote stays JSON
	h.answer = `{"celsius":40,"zones":[{"name":"a \"b\"","celsius":40}]}`
	p.Tick(t0.Add(time.Minute))
	if ev := h.events(); len(ev) != 1 || ev[0] != `{"event":{"kind":"machine","value":"40.0","ref":"a \"b\"","limit":72.5,"stop":85}}` {
		t.Fatalf("told %q", ev)
	}
}

// A reading every `every` seconds, at its first tick first; nothing between. /ui/read: at the next tick.
func TestItReadsEveryPeriod(t *testing.T) {
	h := &fake{answer: pi}
	p := started(t, h)
	n := 0
	for s := 0; s <= 95; s++ { // ticks every second: at 0, 30, 60, 90
		p.Tick(t0.Add(time.Duration(s) * time.Second))
		n += len(h.events())
	}
	if n != 4 || h.asked < 90 { // asked each second (its smoothing window), told each period
		t.Fatalf("%d readings told, %d asked in 95 s at the default 30 s", n, h.asked)
	}
	if c, _ := p.UI("POST", "/ui/read", nil); c != 200 {
		t.Fatal(c)
	}
	p.Tick(t0.Add(96 * time.Second))
	if len(h.events()) != 1 {
		t.Fatal("/ui/read: no reading at the next tick")
	}
	// a period under five seconds in its settings is five
	h.config = []byte(`{"every":1}`)
	p = started(t, h)
	if p.Every() != 5*time.Second || p.Limit() != DefaultLimit {
		t.Fatalf("every %v limit %v", p.Every(), p.Limit())
	}
}

// Settings: its card's form kept and read again; a limit or period out of range, or a sensor the machine does not
// show, refused with its reason, the settings as they were.
func TestSettingsRoundTrip(t *testing.T) {
	h := &fake{answer: pc}
	p := started(t, h)
	if p.Limit() != 75 || p.Every() != 30*time.Second || p.ZoneSetting() != "" {
		t.Fatalf("defaults: %v %v %q", p.Limit(), p.Every(), p.ZoneSetting())
	}
	p.Tick(t0)
	h.events()
	if c, b := p.UI("POST", "/ui/settings", []byte(`{"limit":"70.5","every":"12","zone":"acpitz"}`)); c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	if string(h.config) != `{"supervise":true,"limit":70.5,"stop":85,"every":12,"zone":"acpitz","place":"nina","near_dbm":-75,"phones":[]}` {
		t.Fatalf("kept %s", h.config)
	}
	q := started(t, h)
	if q.Limit() != 70.5 || q.Every() != 12*time.Second || q.ZoneSetting() != "acpitz" {
		t.Fatalf("read again: %v %v %q", q.Limit(), q.Every(), q.ZoneSetting())
	}
	// numbers as numbers too; the zone back to the warmest
	if c, b := p.UI("POST", "/ui/settings", []byte(`{"limit":78,"every":60,"zone":""}`)); c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	if string(h.config) != `{"supervise":true,"limit":78,"stop":85,"every":60,"zone":"","place":"nina","near_dbm":-75,"phones":[]}` {
		t.Fatalf("kept %s", h.config)
	}
	p.Tick(t0.Add(time.Second)) // read again with its new settings at once
	if ev := h.events(); len(ev) != 1 || !strings.Contains(ev[0], `"limit":78`) || !strings.Contains(ev[0], "coretemp") {
		t.Fatalf("after its settings: %q", ev)
	}
	for _, bad := range []string{`{"limit":5}`, `{"limit":"hot"}`, `{"stop":70}`, `{"limit":90}`, `{"stop":200}`, `{"every":4}`, `{"every":"often"}`, `{"zone":"gpu"}`} {
		if c, _ := p.UI("POST", "/ui/settings", []byte(bad)); c != 400 {
			t.Fatalf("%s: %d", bad, c)
		}
	}
	if string(h.config) != `{"supervise":true,"limit":78,"stop":85,"every":60,"zone":"","place":"nina","near_dbm":-75,"phones":[]}` {
		t.Fatalf("refused settings kept: %s", h.config)
	}
	h.setFail = true
	if c, _ := p.UI("POST", "/ui/settings", []byte(`{"limit":70}`)); c != 500 || p.Limit() != 78 {
		t.Fatalf("not kept: %d, limit %v", c, p.Limit())
	}
	if c, _ := p.UI("GET", "/ui/state", nil); c != 405 {
		t.Fatal(c)
	}
	if c, _ := p.UI("POST", "/ui/nothing", nil); c != 404 {
		t.Fatal(c)
	}
}

// Her refusal of the machine's temperature (a machine that shows none) said once in her log, asked again each period
// (not each tick), and said again once it answers; her world's refusal of the reading the same.
func TestARefusalIsLoggedOnce(t *testing.T) {
	h := &fake{refuse: "this machine shows no temperature"}
	p := started(t, h)
	for s := 0; s < 120; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
	}
	if h.asked != 4 {
		t.Fatalf("asked %d times in 120 s", h.asked)
	}
	if n := countLogs(h, "no temperature"); n != 1 {
		t.Fatalf("logged %d times: %q", n, h.logged)
	}
	if len(h.events()) != 0 {
		t.Fatal("a refusal told her world a reading")
	}
	if st := h.lastState(t); st["error"] != "this machine shows no temperature" || st["celsius"] != nil {
		t.Fatalf("its card: %v", st)
	}
	if _, err := p.Tool("host_temperature", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "no temperature") {
		t.Fatalf("its tool: %v", err)
	}
	h.refuse, h.answer = "", pi
	p.Tick(t0.Add(120 * time.Second))
	if len(h.events()) != 1 || countLogs(h, "read again") != 1 {
		t.Fatalf("answering again: %q", h.logged)
	}
	h.world = `home_event: home: unknown event kind "machine"`
	for s := 121; s < 300; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
	}
	if n := countLogs(h, "did not take"); n != 1 {
		t.Fatalf("her world's refusal logged %d times: %q", n, h.logged)
	}
}

// Its tool for her tasks: the reading, the zone and the limit in words; under it, or at or over it.
func TestItsToolSaysTheTemperatureAndTheLimit(t *testing.T) {
	h := &fake{answer: pi}
	p := started(t, h)
	s, err := p.Tool("host_temperature", []byte(`{}`))
	if err != nil || !strings.Contains(s, "61.2 °C (cpu-thermal, averaged over 5 s)") || !strings.Contains(s, "she warns at 75 °C and the machine stops her at 85 °C, 13.8 °C under the warning") {
		t.Fatalf("%q %v", s, err)
	}
	h.answer = `{"celsius":81.04,"zones":[{"name":"cpu-thermal","celsius":81.04},{"name":"gpu","celsius":60}]}`
	p = started(t, h) // a fresh window: the reading is 81.04 alone
	s, _ = p.Tool("host_temperature", nil)
	if !strings.Contains(s, "81.0 °C (cpu-thermal, the warmest of its 2 sensors, averaged over 5 s)") || !strings.Contains(s, "at or over the warning by 6.0 °C") || !strings.Contains(s, "gpu 60.0 °C") {
		t.Fatalf("%q", s)
	}
	if len(h.events()) != 0 {
		t.Fatal("its tool told her world (its readings go by the period)")
	}
	if st := h.lastState(t); st["over"] != true || st["celsius"] != 81.0 {
		t.Fatalf("its card after the tool: %v", st)
	}
	// her home's own: no device, nothing brought, nothing to command
	if s, err := p.Tool("nina_home_discover", []byte(`{"prev":"","overrides":""}`)); err != nil || s != `{"devices":[]}` {
		t.Fatalf("%q %v", s, err)
	}
	if s, err := p.Tool("nina_home_wire", []byte(`{}`)); err != nil || s != `{}` {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := p.Tool("nina_home_do", []byte(`{"kind":"light","op":"on"}`)); err == nil {
		t.Fatal("it commanded something")
	}
	if _, err := p.Tool("tuya_devices", nil); err == nil {
		t.Fatal("a tool it does not have")
	}
}

// Its card's state: the reading, its zone, the limit, over or not, every zone.
func TestItsCardsState(t *testing.T) {
	h := &fake{answer: pc}
	p := started(t, h)
	p.Tick(t0)
	var st map[string]any
	if err := json.Unmarshal(p.State(), &st); err != nil {
		t.Fatalf("%s: %v", p.State(), err)
	}
	if st["celsius"] != 72.5 || st["zone"] != "coretemp Package id 0" || st["limit"] != 75.0 || st["over"] != false ||
		st["every"] != 30.0 || st["at"] != float64(t0.Unix()) || len(st["zones"].([]any)) != 3 {
		t.Fatalf("%v", st)
	}
	if c, _ := p.UI("POST", "/ui/state", []byte(`{}`)); c != 200 || h.lastState(t)["celsius"] != 72.5 {
		t.Fatal("/ui/state: no state on her screens")
	}
}

// A reading in its steady state allocates nothing (the zones' names kept, its buffers made once).
func TestAReadingAllocatesNothing(t *testing.T) {
	h := &fake{answer: pc}
	p := started(t, h)
	p.Tick(t0)
	z := &zeroHost{fake: h}
	p.H = z
	now := t0
	if n := testing.AllocsPerRun(100, func() { now = now.Add(time.Minute); p.Tick(now) }); n != 0 {
		t.Fatalf("%v allocations a reading", n)
	}
	if z.told < 200 { // a reading and its card's state each time
		t.Fatalf("told %d", z.told)
	}
}

// zeroHost answers as the fake does from answers it made once (her facilities' own allocations are hers, not the
// plugin's).
type zeroHost struct {
	*fake
	vals map[string][]byte
	told int
}

func (z *zeroHost) JSON(doc []byte, path string, out []byte) (int, error) {
	v, ok := z.vals[path] // the same answer every time here

	if !ok {
		if z.vals == nil {
			z.vals = map[string][]byte{}
		}
		n, err := z.fake.JSON(doc, path, out)
		if err != nil {
			return 0, err
		}
		v = append([]byte(nil), out[:n]...)
		z.vals[path] = v
	}
	return copy(out, v), nil
}

func (z *zeroHost) Tell(string, []byte) error { z.told++; return nil }

// A PC's core sensor spikes to 100 °C for a second (the maintainer, 2026-12-08): averaged over its 5 s window the
// reading stays under the warning, nothing is told early; a heat that lasts crosses the warning within the window
// and is told at once (not at the next period), and again when it reaches the stop temperature.
func TestASpikeIsSmoothedAndALastingHeatToldAtOnce(t *testing.T) {
	cool := `{"zones":[{"name":"Package id 0","celsius":60},{"name":"Core 3","celsius":62}]}`
	h := &fake{answer: cool}
	p := started(t, h)
	for s := 0; s < 5; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
	}
	if ev := h.events(); len(ev) != 1 {
		t.Fatalf("first reading: told %q", ev)
	}
	h.answer = `{"zones":[{"name":"Package id 0","celsius":61},{"name":"Core 3","celsius":100}]}` // one second of 100
	p.Tick(t0.Add(5 * time.Second))
	if z, _ := p.Reading(); z.Celsius >= p.Limit() {
		t.Fatalf("the spike moved the reading to %v", z.Celsius)
	}
	h.answer = cool
	for s := 6; s < 10; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
	}
	if ev := h.events(); len(ev) != 0 {
		t.Fatalf("a one-second spike was told: %q", ev)
	}
	h.answer = `{"zones":[{"name":"Package id 0","celsius":80},{"name":"Core 3","celsius":80}]}` // lasting heat
	told := -1
	for s := 10; s < 16; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
		if ev := h.events(); len(ev) == 1 && told < 0 {
			told = s
		}
	}
	if told < 0 || told > 14 {
		t.Fatalf("a lasting 80 °C told at second %d (want within the 5 s window)", told)
	}
	h.answer = `{"zones":[{"name":"Package id 0","celsius":90},{"name":"Core 3","celsius":90}]}`
	n := 0
	for s := 16; s < 22; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
		n += len(h.events())
	}
	if n != 1 || p.bandNow() != 2 {
		t.Fatalf("reaching its stop temperature: told %d, band %d", n, p.bandNow())
	}
	if st := h.lastState(t); st["stopping"] != true || st["stop"] != 85.0 || st["window"] != 5.0 {
		t.Fatalf("its card: %v", st)
	}
}

// Its stop temperature: kept above its warn temperature (a setting that would put it under is refused; a kept one
// under it is raised).
func TestItsStopTemperatureStaysAboveItsWarning(t *testing.T) {
	h := &fake{answer: pi, config: []byte(`{"limit":80,"stop":78}`)}
	p := started(t, h)
	if p.Stop() <= p.Limit() {
		t.Fatalf("warn %v stop %v", p.Limit(), p.Stop())
	}
	if c, _ := p.UI("POST", "/ui/settings", []byte(`{"limit":70,"stop":82}`)); c != 200 || p.Stop() != 82 || p.Limit() != 70 {
		t.Fatalf("%d warn %v stop %v", c, p.Limit(), p.Stop())
	}
	if c, _ := p.UI("POST", "/ui/settings", []byte(`{"stop":70}`)); c != 400 || p.Stop() != 82 {
		t.Fatalf("%d stop %v", c, p.Stop())
	}
}

// Supervision off (its default; the maintainer, 2026-12-08: a PC protects itself): nothing read each second, nothing
// told to her world, no reading on its card; its tool still reads once when asked and says it is not supervised.
// Turned on from its card: read and told at its next tick.
func TestSupervisionIsOptional(t *testing.T) {
	h := &fake{answer: pc, config: []byte(`{}`)}
	p := started(t, h)
	if p.Supervise() {
		t.Fatal("supervised by default")
	}
	for s := 0; s < 65; s++ {
		p.Tick(t0.Add(time.Duration(s) * time.Second))
	}
	if h.asked != 0 || len(h.events()) != 0 {
		t.Fatalf("not supervised: asked %d, told her world", h.asked)
	}
	if st := h.lastState(t); st["supervise"] != false || st["celsius"] != nil {
		t.Fatalf("its card: %v", st)
	}
	// Read now, not supervised: its sensors read once for its card (the user, 2026-12-09: on the Pi it did nothing),
	// still nothing told to her world and no headline reading
	if c, _ := p.UI("POST", "/ui/read", nil); c != 200 || h.asked != 1 || len(h.events()) != 0 {
		t.Fatalf("read now, not supervised: %d, asked %d", c, h.asked)
	}
	if st := h.lastState(t); st["celsius"] != nil || len(st["zones"].([]any)) != 3 {
		t.Fatalf("its card after read now: %v", st)
	}
	if s, err := p.Tool("host_temperature", nil); err != nil || !strings.Contains(s, "not supervised") || strings.Contains(s, "warns at") {
		t.Fatalf("%q %v", s, err)
	}
	if c, b := p.UI("POST", "/ui/settings", []byte(`{"supervise":"true"}`)); c != 200 || !p.Supervise() {
		t.Fatalf("%d %s", c, b)
	}
	if !strings.HasPrefix(string(h.config), `{"supervise":true,`) {
		t.Fatalf("kept %s", h.config)
	}
	p.Tick(t0.Add(66 * time.Second))
	if ev := h.events(); len(ev) != 1 {
		t.Fatalf("supervised: told %q", ev)
	}
	if c, _ := p.UI("POST", "/ui/settings", []byte(`{"supervise":"maybe"}`)); c != 400 {
		t.Fatal(c)
	}
}
