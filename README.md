# nina-host-plugin

How warm the machine Nina runs on is: a Raspberry Pi 4 in a closed office, or a PC. Every half minute it reads the
machine's temperature and tells her world, with the warn and stop temperatures the person set, so that her rules
can warn the people around when it overheats. **The decision to warn is not the plugin's**: it measures, and says the reading and its
limit; her rules decide.

**What it reads.** Each second, every sensor the machine shows, each averaged over its last 5 seconds: a PC's core
sensors spike to 100 °C for a moment while the package stays calm, and a spike moves the average by a fifth of it; a
heat that lasts moves it fully within 5 seconds.

**What it tells her.** Every `every` seconds (30 by default), and at once when the reading crosses its warn or stop
temperature, a home event into her world:

```json
{"event":{"kind":"machine","value":"64.1","ref":"cpu-thermal","limit":75,"stop":85}}
```

`value` is the chosen sensor's averaged reading in °C with one decimal, `ref` that sensor's name, `limit` where her
rules warn, `stop` where the machine's guard stops her (both °C). Nina adds the time. The sensor is the warmest the machine shows, or the one the person chose on its card (a
chosen sensor the machine no longer shows: the warmest again, said once in her log).

**Settings** (her Settings, its card): warn at (`limit`, 75 °C by default: a Raspberry Pi 4 slows itself down at
80 °C; a PC's processor often runs warmer, so set it there), stop at (`stop`, 85 °C by default, above the warning: the
machine's own guard reads it from these settings and stops her there), the period (30 s by default, 5 s at least), and the sensor (the warmest
by default). Kept by Nina (config_get/config_set): `{"limit":75,"stop":85,"every":30,"zone":""}` (in her data folder, `plugins-data/host/config`).

**Supervision is optional** (`supervise`, off by default; the maintainer, 2026-12-08): turn it on where the machine
has no protection of its own (a Raspberry Pi, which should be stopped before it smells); a PC or a laptop protects
itself, its cores reaching 100 °C under load. Off, nothing is read each second or told to her world, and the
machine's guard (thermal-guard.sh) stops nothing.

**Her Home page**: no card of its own. When supervised, the reading is a row of her own Sensors card (nina-live),
beside her rooms' thermometers and ventilation, in a warning style at or over the warning.

**Her tasks**: `host_temperature` (read only): the averaged temperature now, its sensor, where she warns and stops, how far under or over the warning,
and the machine's other sensors.

**Her home.** It is one of her home's providers (`home: true`; nina-live `app/homes.go`), so that its readings are
taken as her home's events. It brings no device to her home's map (`nina_home_discover` answers `{"devices":[]}`: a
machine is not a room's thermometer), nothing when it is her home's only provider (`nina_home_wire` answers `{}`),
and has nothing to command (`nina_home_do` is refused).

**How it runs.** Inside Nina's own process, as a WASM module on her plugin contract (nina-live `wasmplug/ABI.md`). The
machine's sensors are read by her `host` facility (the kernel's thermal zones and hardware monitors: a Pi's
cpu-thermal, a PC's coretemp or k10temp; a module has no files of the machine), her JSON facility reads its answer,
and its settings are hers. No goroutines: her ticks drive it. Its buffers are made once and its state is bounded (32
sensors at most, the warmest kept); a reading allocates nothing in the plugin. A machine that shows no temperature
is said once in her log and asked again every period. It needs a Nina with the `host` facility (nina-live
`wasmplug/host.go`).

`plugin/` is the plugin (tested natively with a fake of her facilities), `cmd/nina-host` the module's edge (her
imports, its exports), `web/` its card.

**Build.** TinyGo (its release):

```sh
tinygo build -target=wasip1 -buildmode=c-shared -no-debug -opt=z -o nina-host.wasm ./cmd/nina-host
```

Go builds it too (2.4 MB, mostly Go's runtime):

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o nina-host.wasm ./cmd/nina-host
```

Tests: `go test ./...`. Its CI checks both builds and that fmt, reflect, os, encoding/json and net/http stay out of
the module.

## The owner's phone near

A phone with Nina Pocket paired here is this place's owner (nina-live `docs/design/near-phone.md`). On the Settings
card: a name, **Pair**, then scan the QR code with Nina Pocket (or paste its text). The phone advertises a code
that changes every five minutes; the machine hears it through Nina's `near` facility (which gives this plugin only
those advertisements, nothing of anybody else's) and the plugin tells her world `near` with the phone's name when it
is heard at `near_dbm` (-75 by default) or stronger. What that approves is her rules' decision. No phone paired: the
machine does not listen for one. A key is shown once, while pairing, and kept in the plugin's settings.
