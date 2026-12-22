# Value Generators

Generators mutate parameter-tree leaves on their own profile-fixed interval, independent of the periodic Inform timer. The next periodic Inform reads the current value via the existing `Tree.Get` path, so the ACS sees moving data without any extra wiring.

Six kinds: counter, drift, enum, presence, uptime, wallclock. All inline on a parameter, all targetable via `parameters:` / `objects:` / `groups:` blocks.

## Inline generator block

Co-locate the generator with the leaf it mutates:

```yaml
parameters:
  - path: Device.WAN.Stats.BytesSent
    type: xsd:unsignedInt
    value: "0"
    writable: true
    generator:
      type: counter
      interval: 30s
      min: 0
      max: 4294967295
      step: 12500000
      jitter: 0.2
```

Generators write as the device does, so the target may be read-only to the ACS, which is what a traffic counter or a sensor reading should be. Type constraints depend on the generator kind.

When the parent path uses `{i}` templating (multi-instance object) the inline generator expands to one entry per materialized instance:

```yaml
objects:
  - path: Device.WiFi.SSID
    instances: 2
    parameters:
      - path: Stats.BytesSent
        type: xsd:unsignedInt
        value: "0"
        writable: true
        generator:
          type: counter
          interval: 30s
          min: 0
          max: 4294967295
          step: 4000000
```

Both `Device.WiFi.SSID.1.Stats.BytesSent` and `Device.WiFi.SSID.2.Stats.BytesSent` get their own counter generator.

## counter

Monotonic-with-wraparound. Models byte / packet counters.

```yaml
generator:
  type: counter
  interval: 30s
  min: 0
  max: 4294967295         # the target type's ceiling is enforced
  step: 12500000           # bytes per tick before jitter
  jitter: 0.2              # ±20% uniform variation
```

- **Target leaf**: `xsd:unsignedInt` or `xsd:unsignedLong`, writable.
- **Behavior**: each tick reads current Raw, advances by `step ± jitter*step` (uniform random from per-CPE RNG), wraps `max -> min` when over.
- **Recovers from SPV-clobber**: if an ACS SPVs the leaf outside `[min, max]`, the next tick clamps to `min` and proceeds.
- **Validation**: `step > 0`, `min < max`, `jitter ∈ [0, 1]`, and `max` no higher than the target leaf's type holds: 4294967295 for `xsd:unsignedInt`, 9223372036854775807 (the largest a profile can write) for `xsd:unsignedLong`. A TR-181 byte counter is an `xsd:unsignedLong`, so a counter on one runs past 2^32 the way the device's does.
- **`daily`** (optional, `[0, 1]`): the step follows the time of day, scaled from `1 - daily` at 08:00 to `1 + daily` at 20:00 in the simulator's local time (set `TZ`). A home's traffic climbs into the evening and falls away overnight, and a counter with `daily: 0.8` draws that instead of a straight line.

## drift

Gauge that wanders inside a band. Models RSSI, CPU%, temperature, signal quality.

```yaml
generator:
  type: drift
  interval: 60s
  min: -110                # dBm
  max: -70
  stepMax: 3               # max |delta| per tick
```

- **Target leaf**: `xsd:int` (signed; supports negative gauges like RSSI), or `xsd:unsignedInt` with `min >= 0` (TR-181 types many gauges unsigned: a channel's utilisation, CPU%), writable.
- **Behavior**: each tick picks a uniform delta in `[-stepMax, +stepMax]` and adds it to the current value, clamping to `[min, max]`.
- **`center` and `pull`** (optional): with `pull` above 0, each tick also moves the value `pull` of the way back to `center` (default the middle of the band). A free walk ends up at a bound sooner or later; a client's signal or a noise floor wanders a few dB about where it sits, and `pull: 0.2` draws that.
- **`vary`** (optional): moves `center` once per CPE by up to `vary` either way, so a fleet's homes sit at different levels.
- **`daily`** (optional, `[0, 1]`, needs `pull`): moves `center` through the day by up to `daily` of half the band, lowest at 08:00 and highest at 20:00 local time. A radio's load and temperature rise into the evening.
- **Recovers from SPV-clobber**: out-of-band values clamp to the nearest bound on the next tick.
- **Validation**: `min < max`, `stepMax > 0`, `center` inside the band, `pull` and `daily` in `[0, 1]`.

```yaml
generator: {type: drift, interval: 60s, min: -88, max: -35, stepMax: 2, center: -55, pull: 0.2}
```

## enum

Cycles through a list of string values. Models link state, signal-quality bins, mode flags.

```yaml
generator:
  type: enum
  interval: 5m
  values: [Up, Up, Up, Up, Down]   # 80% Up, 20% Down via repetition
  mode: cycle                       # default; alt: random
```

- **Target leaf**: `xsd:string`, `xsd:boolean`, `xsd:int` or `xsd:unsignedInt`, writable. On a number, repeated values weight it: a count that is nearly always 0 is forty values, two of them not 0.
- **Behavior (cycle)**: walks `values` in order, wrapping to the first when the end is reached. Per-generator state, so duplicate entries advance correctly.
- **Behavior (random)**: each tick picks uniformly from `values`. Repeated entries weight the distribution.
- **Validation**: `values` non-empty, `mode ∈ {cycle, random}`.

## presence

Whether a home's device is connected, on a daily pattern. Models a WiFi client coming and going: an `AssociatedDevice.{i}.Active`.

```yaml
generator: {type: presence, interval: 60s, pattern: commute, share: 0.7}
```

- **Target leaf**: `xsd:boolean`, writable.
- **`pattern`**: when the device is home and on, in the simulator's local time: `always`, `commute` (out 08:00 to 17:30 on weekdays), `school` (out 08:30 to 15:30 on weekdays), `evening` (17:00 to 23:30, and from 10:00 at weekends), `daytime` (off overnight) or `visitor` (some afternoons a week). Each device's day is shifted by up to an hour, so a home's phones do not all leave on the same minute.
- **`share`** (`[0, 1]`, default 1): the chance the device is in a given CPE's home at all, decided once per CPE. A fleet's homes then have different devices.
- **`group`**: rows with the same group decide `share` together, so an extender and the devices behind it are in the same homes.

## uptime

Monotonic seconds since the generator was constructed. Models `Device.DeviceInfo.UpTime`.

```yaml
generator:
  type: uptime
  interval: 1s
```

- **Target leaf**: `xsd:unsignedInt`, writable.
- **Behavior**: each tick writes `time.Since(start).Seconds()` as an integer. Monotonic; never goes backwards.
- **No knobs**: the only parameter is `interval`.

## wallclock

Current UTC time formatted as RFC 3339. Models `Device.Time.CurrentLocalTime` and any leaf that reflects "now".

```yaml
generator:
  type: wallclock
  interval: 1s
```

- **Target leaf**: `xsd:dateTime`, writable.
- **Behavior**: each tick writes `time.Now().UTC().Format(time.RFC3339)`.
- **No knobs**: the only parameter is `interval`.

## Determinism

Counter jitter, drift random walk, and enum random mode all consume a per-generator `*rand.Rand` derived from the per-CPE RNG (see [Multi-CPE Fleets](multi-cpe.md#determinism)). Pass `--seed=N` to reproduce a run byte-for-byte; without it, the simulator picks a time-derived seed and logs it as `root_seed=<N>` so you can replay later.

## Generator writes are silent

Generators do **not** fire `4 VALUE CHANGE` Informs on each tick. The next periodic Inform reports new values via the existing read path. If you need the ACS to be notified the moment a counter ticks, that's a separate `Notification=2` SPA call from the ACS side.

## Concurrency

Each generator runs in its own goroutine watching a `*time.Timer`. Tree writes go through the `paramtree.Tree` RWMutex which serializes against SPV and the Inform builder. An error in one generator's tick (e.g., transient validation failure) is logged but doesn't stop the goroutine; the loop continues. Errors in one generator never affect others.

## Profile-side validation

The loader rejects:

- Generator `type` not in `{counter, drift, enum, uptime, wallclock}`.
- Target leaf type doesn't match the generator's requirement.
- Target leaf not writable.
- Counter knobs invalid (step=0, min≥max, max above uint32, jitter outside [0,1]).
- Drift knobs invalid (min≥max, stepMax≤0).
- Enum `values` empty or `mode` invalid.
- Two generators on the same path (top-level `generators:` and inline form on the same leaf).
- Inline generator on an `{i}`-templated parameter without `instances: N`.
