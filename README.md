<p align="center">
  <img src="logo.png" alt="cpe-labs" width="480">
</p>

**Simulated broadband gateways for testing an ACS, a USP Controller, a Bulk Data collector or an on-gateway agent, with no hardware.**

Documentation: [docs.cpe-labs.ispx.co](https://docs.cpe-labs.ispx.co/)

## What you can test with it

| You are testing | cpe-labs gives you | Start at |
| --- | --- | --- |
| An ACS (TR-069) | Fleets of simulated CPEs that inform, answer RPCs and take connection requests | [Quickstart](docs/guides/quickstart.md) |
| A USP Controller (TR-369) | The same fleets as USP agents on your MQTT broker | [USP](docs/guides/usp.md) |
| A Bulk Data collector | Gateways that post TR-181 reports to it, with or without an ACS, and days of history on first contact | [CLI](docs/reference/cli.md) |
| How your platform copes at scale | 150k to 200k CPEs across processes, each one distinct | [Large fleets](docs/guides/large-fleets.md) |
| Your platform against a real client stack | Real firmware in a container: prplOS, OpenWrt, RDK-B, or the icwmp TR-069 client | [Harnesses](#real-firmware-in-a-container) |
| An app the gateway installs | Gateways that install, run and remove it, and let it add to the data model | [USP Services](docs/guides/usp-services.md) |
| An agent that reads the Wi-Fi chipset | A gateway that answers Broadcom's `wl` and Qualcomm's `iw` | [Chipset tools](docs/guides/chipset.md) |

## Quick start

A release includes the binary and the profiles:

```bash
curl -LO https://github.com/ispx-limited/cpe-labs/releases/latest/download/cpe-labs_linux_amd64.tar.gz
tar xzf cpe-labs_linux_amd64.tar.gz
```

```bash
# TR-069, against your ACS
./cpe-sim --profile=profiles/example-tr181-minimal.yaml --acs-url=http://your-acs:7547/

# TR-369, against your Controller's MQTT broker
./cpe-sim --profile=profiles/example-tr181-minimal.yaml --usp-broker=your-broker:1883

# Both at once, over one shared tree
./cpe-sim --profile=profiles/example-zyxel-ex3301/ --acs-url=http://your-acs:7547/ --usp-broker=your-broker:1883

# No ACS: the gateways post Bulk Data straight to a collector, starting with a day of history
./cpe-sim --profile=profiles/example-wifi-analytics/ --standalone --history=24h
```

Or with Docker, which carries the profiles at `/profiles/`:

```bash
docker run --rm ispxhq/cpe-labs --profile=/profiles/example-tr181-minimal.yaml --acs-url=http://your-acs:7547/
```

Other platforms are on the [releases page](https://github.com/ispx-limited/cpe-labs/releases). Building from source needs Go 1.25+ and `make build`.

## What the simulator does

### Fleets

- **Thousands of CPEs in one process**, each with its own serial, MAC, addresses, hostnames and state. Set `fleet.count` in the profile.
- **Shards across processes** with `--fleet-offset`, so several processes carve one fleet without colliding.
- **Boots like a fleet**, spread over a window with `--boot-ramp`, not all in the same second.
- **Replays exactly** with `--seed=N`. Without it every run is a different noisy fleet.
- **Starts with a past.** `--history=24h` runs each device through that span first, so counters and reports begin where a day-old device would be.

Guides: [fleets and placeholders](docs/guides/multi-cpe.md), [large fleets](docs/guides/large-fleets.md).

### TR-069 (CWMP)

- **RPCs:** Get and Set parameter values, names and attributes, AddObject, DeleteObject, Download, Upload, Reboot, FactoryReset, ChangeDUState, GetRPCMethods.
- **Sessions as a CPE runs them:** the right event codes, one session at a time, retry with the standard backoff, Basic and Digest auth with credentials the ACS can rotate.
- **Connection requests three ways:** HTTP, UDP through STUN (Annex G) and XMPP (Annex K).
- **The awkward parts:** notification attributes honoured, writes a device applies only after the session (Status 1), spec-accurate faults, reboot and factory reset that take time.

Guides: [pointing at an ACS](docs/guides/acs-integration.md), [scheduler](docs/guides/scheduler.md), [connection requests](docs/guides/connection-request.md), [XMPP](docs/guides/xmpp-connection-requests.md).

### TR-369 (USP)

- **Messages:** Get, Set, Add, Delete, GetInstances, GetSupportedDM, Operate.
- **Notifications from real subscriptions:** Boot!, OnBoardRequest, ValueChange, ObjectCreation, ObjectDeletion, OperationComplete.
- **Commands:** Reboot(), FactoryReset(), firmware Download() and Activate(), and the software module commands.
- **Over MQTT 3.1.1**, with one password per agent derived from a shared secret if you want one.
- **Dual-stack:** run both protocols on one device and a change made over one is seen over the other.

Guide: [USP](docs/guides/usp.md).

### Bulk Data

- **HTTP Bulk Data (TR-157 Annex A):** the ACS or Controller configures a profile, and the device posts reports on its schedule.
- **Over USP** the same profiles push reports as the `Push!` event.
- **With no ACS at all:** `--standalone` runs only the devices and their reports, for testing a collector alone.

Reference: [profile schema](docs/reference/profile-yaml.md), [CLI](docs/reference/cli.md).

### Devices that behave

- **Values that move:** counters climb, gauges drift around a level, states cycle, clients come and go. Load and traffic follow the time of day, and each home sits at its own level.
- **Firmware upgrades that happen:** a Download is fetched, the device goes dark, and it boots reporting the new version. Two firmware banks over USP.
- **Software modules (TR-157):** install, update and uninstall an app, which adds its own objects to the data model.
- **Diagnostics the ACS starts:** ping, traceroute, DNS lookup, speed and capacity tests, a neighbouring Wi-Fi scan, and others a profile declares.
- **Homes, not parameter lists:** LAN hosts with believable names, Wi-Fi clients with signal and rates, mesh extenders, NAT port mappings the ACS adds, voice lines with scripted calls.

Guides: [generators](docs/guides/generators.md), [firmware](docs/guides/firmware.md), [software modules](docs/guides/software-modules.md).

### Failures on demand

- **A WAN outage** on a signal: the uplink goes away for a window and the management plane has to find out as it would in the field.
- **A device that changes behind the ACS's back**, or stops answering connection requests, through a local control API.
- **Transfers and installs that fail** with the fault code you choose.

Guides: [local control](docs/guides/local-control.md), [profile schema](docs/reference/profile-yaml.md).

## Any vendor, from a profile

A profile is a YAML file, or a directory of them, that describes one device: its parameter tree, what each Inform carries, how its values move and how its fleet is numbered. TR-181 and TR-098 are both supported, with vendor extensions. Adding a device needs no code.

Nineteen profiles ship, covering gateways, cable and GPON units, a mesh extender, Wi-Fi 6 and Wi-Fi 7, voice, and deliberately unhealthy and very large fleets. Some are converted from a real unit's data model and some are modelled from public datasheets; each says which. The list, and what each is for, is in [profiles/](profiles/README.md).

```yaml
deviceIdPaths:
  manufacturer: Device.DeviceInfo.Manufacturer
  oui:          Device.DeviceInfo.ManufacturerOUI
  productClass: Device.DeviceInfo.ProductClass
  serialNumber: Device.DeviceInfo.SerialNumber

parameters:
  - {path: Device.DeviceInfo.Manufacturer, value: "ExampleVendor"}
  - {path: Device.DeviceInfo.ManufacturerOUI, value: "0011AA"}
  - {path: Device.DeviceInfo.ProductClass, value: "ExampleRouter"}
  - {path: Device.DeviceInfo.SerialNumber, value: "EX0000001"}

  # A counter that climbs by itself, on two instances.
  - path: Device.WiFi.SSID.{i}.Stats.BytesSent
    type: xsd:unsignedInt
    instances: 2
    generator: {type: counter, interval: 30s, min: 0, max: 4294967295, step: 6000000, jitter: 0.3}

informParameters:
  bootstrap: [Device.DeviceInfo.Manufacturer, Device.DeviceInfo.SerialNumber]
```

Guides: [writing a profile](docs/guides/profiles.md), [schema reference](docs/reference/profile-yaml.md).

## Real firmware in a container

For when a model is not enough and the question is what a real stack does.

| Harness | What runs | Use it for |
| --- | --- | --- |
| [icwmp](docs/guides/icwmp.md) | The iopsys TR-069 client and data model daemons | An ACS against a client nobody modelled, and STUN behind a real NAT |
| [prplOS](docs/guides/prplos.md) | prplOS firmware under QEMU, with its own TR-069 client, USP agent and container runtime | Installing and running apps end to end |
| [OpenWrt](docs/guides/openwrt.md) | OpenWrt 24.10 with the iopsys TR-069 and TR-369 stack, built in Docker | The same, on a second gateway, and what an integrator's build needs |
| [RDK-B](docs/guides/rdkb.md) | RDK-B on its reference board under QEMU | The RDK-B control plane and app installs |
| [Chipset tools](docs/guides/chipset.md) | `wl` and `acs_cli2` (Broadcom), `iw` and `hostapd_cli` (Qualcomm), over a simulated home | Agents that read the radio from the gateway |

The firmware harnesses can also put a device in the home on the gateway's LAN, run an app as a [USP Service](docs/guides/usp-services.md), and put the gateway's WAN [behind a real BNG](docs/guides/behind-a-bng.md).

## Limitations

- **The simulator models the management plane only.** No operating system, data plane or radio physics. The harnesses are for those.
- **USP runs over MQTT.** No WebSocket or STOMP transport.
- **A profile is as true as its source.** One modelled from a datasheet reports what the standard says a device should, not what that firmware really does.
- **The firmware harnesses are x86-64 or emulated, and slow to build.** Each guide lists what it cannot do.
- **The Qualcomm chipset output is modelled from source**, not captured from a gateway. The Broadcom output follows captures.

## Development

Go 1.25+ and `golangci-lint`.

```bash
make test    # go test ./...
make lint    # golangci-lint run
make build   # bin/cpe-sim
make golden  # regenerate recorded output after a deliberate change
```

Contributions are welcome, profiles most of all. See [CONTRIBUTING.md](CONTRIBUTING.md).
