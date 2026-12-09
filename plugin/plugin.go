// Package plugin is the host plugin: the temperature of the machine Nina runs on (a Raspberry Pi 4 in an office, a
// PC), read through her host facility and told to her world, so that her rules can warn the people around when it
// overheats. Whether to warn is never its decision: it measures, and says the reading and the limit the person set.
//
// On Nina's plugin contract (nina-live wasmplug/ABI.md), driven by her calls and no goroutines of its own:
//
//   - Tick, every second: the machine's temperature asked of her and each sensor smoothed over the last Window
//     seconds (a PC's core sensors spike to 100 °C for a moment: the maintainer, 2026-12-08); every `every` seconds
//     (30 by default), and at once when the reading crosses its warn or stop temperature, the zone chosen (the
//     person's, else the warmest) told to her world as a home event:
//     {"event":{"kind":"machine","value":"64.1","ref":"cpu-thermal","limit":75,"stop":85}} (she adds the time;
//     limit: where her rules warn; stop: where the machine's guard stops her, thermal-guard.sh reading it from
//     these settings); its card's state on her screens (plugin_event host_state);
//   - Tool: host_temperature for her tasks (how warm the machine is, and its limit), and her home's own
//     (nina_home_discover: no device for her home's map; nina_home_wire: it brings nothing; nina_home_do: nothing
//     to command);
//   - UI: its card's calls (/ui/state, /ui/settings, /ui/read).
//
// Its settings are Nina's to keep (config_get, config_set): {"supervise":false,"limit":75,"stop":85,"every":30,
// "zone":""}; limit is the warn temperature (its old name kept), stop above it. Supervision is the person's choice
// (the maintainer, 2026-12-08: a Raspberry Pi has no protection of its own and should be stopped before it smells; a
// PC or a laptop protects itself, its cores reaching 100 °C under load): off, nothing is read each second nor told
// to her world, and the machine's guard (thermal-guard.sh) stops nothing.
package plugin

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultLimit (warn): a Raspberry Pi 4 slows itself down at 80 °C; 75 warns before it does.
	DefaultLimit = 75.0
	// DefaultStop: where the machine's guard stops her (pero's, 2026-12-08: 85, the Pi 4's hard cap).
	DefaultStop = 85.0
	// DefaultSupervise: off; the person turns it on where the machine has no protection of its own (a Pi).
	DefaultSupervise = false
	// Window: the seconds (one reading a tick) each sensor's reading is averaged over.
	Window = 5
	// DefaultEvery: seconds between readings.
	DefaultEvery = 30
	// MinEvery: the shortest period the person may set.
	MinEvery = 5
	// MinLimit and MaxLimit bound the limit the person may set (°C).
	MinLimit, MaxLimit = 30.0, 120.0
	maxZones           = 32 // the zones it keeps of an answer (a PC shows a dozen or two)
)

// Zone is one of the machine's sensors and its reading.
type Zone struct {
	Name    string
	Celsius float64
}

// Plugin is its state: bounded (a fixed array of zones), nothing that grows.
type Plugin struct {
	H Host

	supervise bool          // the person's choice: read, told and guarded only when on
	limit     float64       // °C: where her rules warn
	stop      float64       // °C: where the machine's guard stops her (above limit)
	every     time.Duration // between readings
	zone      string        // the person's choice of sensor ("" the warmest)

	zones   [maxZones]Zone // the last answer's sensors, each smoothed over its last Window readings
	nz      int
	hist    [maxZones][Window]float64 // each sensor's last readings, a ring at hpos
	hn      [maxZones]int             // how many of them are its own (a sensor new at its place starts again)
	hpos    int
	band    int       // the chosen reading's band told last: 0 under its warn, 1 warn, 2 stop; -1 none yet
	pick    int       // the zone told (an index into zones; -1 none yet)
	at      time.Time // when they were read
	due     time.Time // the next reading (zero: at the next tick)
	refused string    // the facility's last refusal, logged once ("" it answers)
	told    string    // her world's last refusal of a reading, logged once
	screens string    // her screens' last refusal, logged once
	missing string    // the person's zone not seen, logged once

	near nearState // the owner's phone near (near.go)
}

// zone paths in the facility's answer, made once
var namePath, celsiusPath [maxZones]string

func init() {
	for i := range maxZones {
		at := "zones." + strconv.Itoa(i) + "."
		namePath[i], celsiusPath[i] = at+"name", at+"celsius"
	}
}

// Start reads its settings (none: the defaults); its first reading at its first tick.
func (p *Plugin) Start() error {
	p.supervise, p.limit, p.stop, p.every, p.zone, p.pick, p.band = DefaultSupervise, DefaultLimit, DefaultStop, DefaultEvery*time.Second, "", -1, -1
	p.startNear(nil)
	n, err := p.H.ConfigGet(cfgBuf[:])
	if err != nil || n == 0 {
		return err
	}
	b := cfgBuf[:n]
	p.startNear(b)
	p.supervise = string(value(p.H, b, "supervise")) == "true"
	if v, ok := number(p.H, b, "limit"); ok && v >= MinLimit && v <= MaxLimit {
		p.limit = v
	}
	if v, ok := number(p.H, b, "stop"); ok && v >= MinLimit && v <= MaxLimit {
		p.stop = v
	}
	if p.stop <= p.limit { // kept above its warn
		p.stop = min(max(DefaultStop, p.limit+5), MaxLimit)
	}
	if v, ok := number(p.H, b, "every"); ok {
		p.every = time.Duration(max(int(v), MinEvery)) * time.Second
	}
	if v := value(p.H, b, "zone"); v != nil {
		p.zone = string(v)
	}
	return nil
}

// Limit, Every and ZoneSetting are its settings now.
func (p *Plugin) Supervise() bool       { return p.supervise }
func (p *Plugin) Limit() float64        { return p.limit }
func (p *Plugin) Stop() float64         { return p.stop }
func (p *Plugin) Every() time.Duration  { return p.every }
func (p *Plugin) ZoneSetting() string   { return p.zone }
func (p *Plugin) Zones() []Zone         { return p.zones[:p.nz] }
func (p *Plugin) Reading() (Zone, bool) { return p.chosen() }
func (p *Plugin) chosen() (z Zone, ok bool) {
	if p.pick < 0 || p.pick >= p.nz {
		return Zone{}, false
	}
	return p.zones[p.pick], true
}

func (p *Plugin) save() error {
	b := strconv.AppendBool(append(cfgBuf[:0], `{"supervise":`...), p.supervise)
	b = plain(append(b, `,"limit":`...), p.limit)
	b = plain(append(b, `,"stop":`...), p.stop)
	b = strconv.AppendInt(append(b, `,"every":`...), int64(p.every/time.Second), 10)
	b = quote(append(b, `,"zone":`...), p.zone)
	b = p.saveNear(b)
	return p.H.ConfigSet(append(b, '}'))
}

// Tick: a reading each second into each sensor's window; told to her world (and her screens) when one is due or
// the smoothed reading has crossed its warn or stop temperature.
func (p *Plugin) Tick(now time.Time) {
	p.nearTick(now)
	if !p.supervise { // not watched: its card's state at its period (the phones), nothing read nor told
		if !now.Before(p.due) {
			p.due = now.Add(p.every)
			p.event()
		}
		return
	}
	if p.refused != "" && now.Before(p.due) { // refused: asked again at its period, not each second
		return
	}
	read := p.measure(now)
	band := p.bandNow()
	if now.Before(p.due) && band == p.band {
		return
	}
	p.due = now.Add(p.every)
	if read {
		p.band = band
		p.tellWorld()
	}
	p.event()
}

// bandNow: the chosen (smoothed) reading against its warn and stop temperatures (-1: no reading).
func (p *Plugin) bandNow() int {
	z, ok := p.chosen()
	switch {
	case !ok:
		return -1
	case z.Celsius >= p.stop:
		return 2
	case z.Celsius >= p.limit:
		return 1
	}
	return 0
}

// measure asks her the machine's temperature and chooses its zone; false when she refused (logged once, until she
// answers again).
func (p *Plugin) measure(now time.Time) bool {
	if err := p.read(); err != nil {
		if r := err.Error(); r != p.refused {
			p.refused = r
			p.H.Log("the machine's temperature: " + r + " (asked again every " + strconv.Itoa(int(p.every/time.Second)) + " s)")
		}
		return false
	}
	if p.refused != "" {
		p.refused = ""
		p.H.Log("the machine's temperature is read again")
	}
	p.at = now
	p.choose()
	return true
}

// read: the host facility's answer into its zones (their names kept when they are the same: nothing made then).
func (p *Plugin) read() error {
	n, err := p.H.Machine("temperature", answerBuf[:])
	if err != nil {
		return err
	}
	doc := answerBuf[:n]
	nz := 0
	for i, c := 0, min(count(p.H, doc, "zones#"), maxZones); i < c; i++ {
		v, ok := number(p.H, doc, celsiusPath[i])
		if !ok {
			continue
		}
		name := value(p.H, doc, namePath[i])
		if string(name) != p.zones[nz].Name {
			p.zones[nz].Name = string(name)
			p.hn[nz] = 0 // another sensor at this place: its window starts again
		}
		p.zones[nz].Celsius = p.smooth(nz, v)
		nz++
	}
	if nz == 0 { // no zones: its warmest alone, if it says one
		v, ok := number(p.H, doc, "celsius")
		if !ok {
			p.nz, p.pick = 0, -1
			return errors.New("its answer has no temperature")
		}
		if p.zones[0].Name != "machine" {
			p.zones[0].Name = "machine"
			p.hn[0] = 0
		}
		p.zones[0].Celsius, nz = p.smooth(0, v), 1
	}
	p.nz = nz
	p.hpos = (p.hpos + 1) % Window
	return nil
}

// smooth keeps reading v of sensor i in its window and answers the window's mean: a moment's spike (a PC's core at
// 100 °C for a second) moves it by a fifth, a lasting heat by all of it within Window seconds.
func (p *Plugin) smooth(i int, v float64) float64 {
	p.hist[i][p.hpos] = v
	p.hn[i] = min(p.hn[i]+1, Window)
	sum := 0.0
	for k := range p.hn[i] {
		sum += p.hist[i][(p.hpos-k+Window)%Window]
	}
	return sum / float64(p.hn[i])
}

// choose: the person's zone when the machine shows it, else the warmest (the safe side: no zone is warmer).
func (p *Plugin) choose() {
	p.pick = 0
	for i := 1; i < p.nz; i++ {
		if p.zones[i].Celsius > p.zones[p.pick].Celsius {
			p.pick = i
		}
	}
	if p.zone == "" {
		p.missing = ""
		return
	}
	for i := range p.nz {
		if strings.EqualFold(p.zones[i].Name, p.zone) {
			p.pick, p.missing = i, ""
			return
		}
	}
	if p.missing != p.zone {
		p.missing = p.zone
		p.H.Log("no sensor " + strconv.Quote(p.zone) + " on this machine now: the warmest instead (" + p.zones[p.pick].Name + ")")
	}
}

// HomeEvent is the reading as her world takes it (home_event's arg): kind machine, the value with one decimal, the
// zone's name, the limit.
func (p *Plugin) HomeEvent() []byte {
	z, _ := p.chosen()
	b := tenth(append(tellBuf[:0], `{"event":{"kind":"machine","value":"`...), z.Celsius)
	b = quote(append(b, `","ref":`...), z.Name)
	b = plain(append(b, `,"limit":`...), p.limit)
	b = plain(append(b, `,"stop":`...), p.stop)
	return append(b, `}}`...)
}

// tellWorld: the reading to her world; her refusal logged once (not one of her home's providers here, her world
// not taking this kind yet), until she takes one again.
func (p *Plugin) tellWorld() {
	if err := p.H.Tell("home_event", p.HomeEvent()); err != nil {
		if r := err.Error(); r != p.told {
			p.told = r
			p.H.Log("her world did not take the reading: " + r)
		}
		return
	}
	p.told = ""
}

// State is what its card shows, as JSON (a view of tellBuf's tail, valid until the next state or event).
func (p *Plugin) State() []byte { return p.state(tellBuf[:0]) }

func (p *Plugin) state(b []byte) []byte {
	b = strconv.AppendBool(append(b, `{"supervise":`...), p.supervise)
	b = plain(append(b, `,"limit":`...), p.limit)
	b = plain(append(b, `,"stop":`...), p.stop)
	b = strconv.AppendInt(append(b, `,"every":`...), int64(p.every/time.Second), 10)
	b = strconv.AppendInt(append(b, `,"window":`...), Window, 10)
	b = quote(append(b, `,"setting":`...), p.zone)
	if z, ok := p.chosen(); ok && p.supervise {
		b = tenth(append(b, `,"celsius":`...), z.Celsius)
		b = quote(append(b, `,"zone":`...), z.Name)
		b = strconv.AppendBool(append(b, `,"over":`...), z.Celsius >= p.limit)
		b = strconv.AppendBool(append(b, `,"stopping":`...), z.Celsius >= p.stop)
		b = strconv.AppendInt(append(b, `,"at":`...), p.at.Unix(), 10)
	}
	b = append(b, `,"zones":[`...)
	for i := range p.nz {
		if i > 0 {
			b = append(b, ',')
		}
		b = quote(append(b, `{"name":`...), p.zones[i].Name)
		b = append(tenth(append(b, `,"celsius":`...), p.zones[i].Celsius), '}')
	}
	b = append(b, ']')
	if p.refused != "" {
		b = quote(append(b, `,"error":`...), p.refused)
	}
	if p.missing != "" {
		b = quote(append(b, `,"missing":`...), p.missing)
	}
	b = p.nearCard(b)
	return append(b, '}')
}

// event: its state on her screens (its card's).
func (p *Plugin) event() {
	b := p.state(append(tellBuf[:0], `{"kind":"host_state","data":`...))
	if err := p.H.Tell("plugin_event", append(b, '}')); err != nil {
		if r := err.Error(); r != p.screens {
			p.screens = r
			p.H.Log("her screens: " + r)
		}
		return
	}
	p.screens = ""
}

// Tool is one of its tools: host_temperature for her tasks; nina_home_* her home's own.
func (p *Plugin) Tool(name string, args []byte) (string, error) {
	switch name {
	case "host_temperature":
		return p.words()
	case "nina_home_discover": // a machine is not a room's thermometer: no device for her home's map
		return `{"devices":[]}`, nil
	case "nina_home_wire": // it brings her home nothing but its readings (home_event)
		return `{}`, nil
	case "nina_home_do":
		return "", errors.New("the host plugin has nothing to command: it only reads the machine's temperature")
	}
	return "", errors.New("no tool " + name)
}

// words: the machine's temperature now and its limit, for her tasks.
func (p *Plugin) words() (string, error) {
	now := p.H.Now()
	fresh := p.measure(now)
	if fresh {
		p.event()
	}
	z, ok := p.chosen()
	if !ok {
		return "", errors.New("the machine's temperature cannot be read: " + p.refused)
	}
	var b []byte
	b = append(b, "The machine Nina runs on: "...)
	b = tenth(b, z.Celsius)
	b = append(b, " °C ("...)
	b = append(b, z.Name...)
	if p.zone == "" && p.nz > 1 {
		b = append(b, ", the warmest of its "...)
		b = strconv.AppendInt(b, int64(p.nz), 10)
		b = append(b, " sensors"...)
	}
	b = append(b, ", averaged over "...)
	b = strconv.AppendInt(b, Window, 10)
	if !p.supervise {
		b = append(b, " s). Its temperature is not supervised (off on her Settings): she does not warn and the machine is not stopped."...)
		return string(b), nil
	}
	b = append(b, " s); she warns at "...)
	b = plain(b, p.limit)
	b = append(b, " °C and the machine stops her at "...)
	b = plain(b, p.stop)
	b = append(b, " °C"...)
	if d := z.Celsius - p.limit; d >= 0 {
		b = append(b, ": at or over the warning by "...)
		b = tenth(b, d)
		b = append(b, " °C (a Raspberry Pi slows itself down at 80 °C)"...)
	} else {
		b = append(b, ", "...)
		b = tenth(b, -d)
		b = append(b, " °C under the warning"...)
	}
	b = append(b, '.')
	if !fresh {
		b = append(b, " (Read at "...)
		b = append(b, p.at.Format("15:04")...)
		b = append(b, "; now: "...)
		b = append(b, p.refused...)
		b = append(b, ".)"...)
	}
	if p.nz > 1 {
		b = append(b, "\nIts sensors: "...)
		for i := range p.nz {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = append(b, p.zones[i].Name...)
			b = append(b, ' ')
			b = tenth(b, p.zones[i].Celsius)
			b = append(b, " °C"...)
		}
		b = append(b, '.')
	}
	return string(b), nil
}

var ok = []byte("{}")

// UI is its card's call: its status and answer.
func (p *Plugin) UI(method, path string, body []byte) (int, []byte) {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if method != "POST" {
		return 405, []byte("POST")
	}
	switch path {
	case "/ui/state":
		p.event()
	case "/ui/read":
		if !p.supervise { // not watched: read once for its card now (its sensors), nothing told to her world
			p.measure(p.H.Now())
			p.event()
			break
		}
		p.due = time.Time{} // its next tick
	case "/ui/settings":
		supervise, limit, stop, every, zone := p.supervise, p.limit, p.stop, p.every, p.zone
		if v := value(p.H, body, "supervise"); len(v) > 0 {
			switch strings.TrimSpace(string(v)) {
			case "true", "on", "1":
				supervise = true
			case "false", "off", "0":
				supervise = false
			default:
				return 400, []byte("supervise: true or false")
			}
		}
		if v := value(p.H, body, "limit"); len(v) > 0 {
			f, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
			if err != nil || f < MinLimit || f > MaxLimit {
				return 400, []byte("its warn temperature: from 30 to 120 °C")
			}
			limit = f
		}
		if v := value(p.H, body, "stop"); len(v) > 0 {
			f, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
			if err != nil || f < MinLimit || f > MaxLimit {
				return 400, []byte("its stop temperature: from 30 to 120 °C")
			}
			stop = f
		}
		if stop <= limit {
			return 400, []byte("its stop temperature must be above its warn temperature")
		}
		if v := value(p.H, body, "every"); len(v) > 0 {
			s, err := strconv.Atoi(strings.TrimSpace(string(v)))
			if err != nil || s < MinEvery || s > 24*3600 {
				return 400, []byte("its period: a number of seconds, 5 at least")
			}
			every = time.Duration(s) * time.Second
		}
		if v := value(p.H, body, "zone"); v != nil {
			zone = strings.TrimSpace(string(v))
			if zone != "" && p.nz > 0 && !p.has(zone) {
				return 400, []byte("no sensor " + strconv.Quote(zone) + " on this machine")
			}
		}
		wasSupervise, wasLimit, wasStop, wasEvery, wasZone := p.supervise, p.limit, p.stop, p.every, p.zone
		p.supervise, p.limit, p.stop, p.every, p.zone = supervise, limit, stop, every, zone
		if err := p.save(); err != nil {
			p.supervise, p.limit, p.stop, p.every, p.zone = wasSupervise, wasLimit, wasStop, wasEvery, wasZone
			return 500, []byte(err.Error())
		}
		p.due = time.Time{} // read and told with its new settings at its next tick
		p.event()
	default:
		if code, body, handled := p.nearUI(path, body); handled {
			return code, body
		}
		return 404, []byte("no " + path)
	}
	return 200, ok
}

func (p *Plugin) has(zone string) bool {
	for i := range p.nz {
		if strings.EqualFold(p.zones[i].Name, zone) {
			return true
		}
	}
	return false
}
