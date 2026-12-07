# nina-host-plugin

How warm the machine Nina runs on is: a Raspberry Pi 4 in a closed office, or a PC. Every half minute it reads the
machine's temperature and tells her world, with the limit the person set, so that her rules can warn the people
around when it overheats. **The decision to warn is not the plugin's**: it measures, and says the reading and its
limit; her rules decide.

**What it tells her.** Every `every` seconds (30 by default) a home event into her world:

```json
{"event":{"kind":"machine","value":"64.1","ref":"cpu-thermal","limit":75}}
```

`value` is the chosen sensor's reading in °C with one decimal, `ref` that sensor's name, `limit` the person's limit
in °C. Nina adds the time. The sensor is the warmest the machine shows, or the one the person chose on its card (a
chosen sensor the machine no longer shows: the warmest again, said once in her log).

**Settings** (her Settings, its card): the limit (75 °C by default: a Raspberry Pi 4 slows itself down at 80 °C; a PC's
processor often runs warmer, so set it there), the period (30 s by default, 5 s at least), and the sensor (the warmest
by default). Kept by Nina (config_get/config_set): `{"limit":75,"every":30,"zone":""}`.

**Her Home page**: one line, "This machine: 64.1 °C (limit 75 °C)", in a warning style at or over the limit.

**Her tasks**: `host_temperature` (read only): the temperature now, its sensor, the limit, how far under or over it,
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
