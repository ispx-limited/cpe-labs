# Emulated Gateway: RDK-B

This harness runs RDK-B, the broadband stack RDK Central publishes, on
its reference board for Arm virtual machines, booted under QEMU inside a
container. Its TR-069 client, its USP agent and its TR-181 data model
are the ones RDK-B ships.

It is for the **TR stack and the control plane** only: TR-069 and
TR-369 sessions, the data model, provisioning, firmware and parameter
work, and telemetry. It is not a model of an RDK-B gateway's data plane
or radios, and it does not run apps:

- There is no Wi-Fi hardware, so nothing under `Device.WiFi.`
  describes a real radio or client.
- The LAN, WAN and VLAN managers run, but against two virtual NICs, not
  a switch or a modem.
- Apps are out of scope. RDK-B lists execution environments under
  `Device.SoftwareModules.`, but installing apps from an ACS on RDK-B
  needs its apps framework (`meta-rdk-broadband-apps`), which this
  image does not include. The
  [prplOS](prplos.md) and [OpenWrt](openwrt.md) harnesses are the ones
  for app installs.

| Part | Component | What it does here |
|------|-----------|-------------------|
| TR-069 client | `CcspTr069PaSsp` | CWMP sessions with the ACS |
| TR-369 agent | `obuspa` with RDK's vendor plugin (`usp-pa`) | The USP agent, and the USP Broker on its Unix domain sockets |
| Data model | `CcspPandMSsp` and the other CCSP components, over `rbus` | Serves TR-181 to both agents |
| Platform | `hal-platform-generic` | Identity, read from the devicetree |

## Build

RDK Central publishes no images, so the image is built here, from RDK-B
2026Q1 for Yocto kirkstone with every layer pinned in
`harness/rdkb/build/manifest.xml`. The build runs in a container
against a named volume that holds Yocto's downloads and shared state:

```bash
docker build -t rdkb-build harness/rdkb/build/
docker run --rm -v rdkb-work:/work rdkb-build
```

The first build compiles a whole distribution, its cross-compiler and
kernel included: an hour or more on 24 cores, and up to 40 GB in the
volume at its peak. Later builds reuse the volume and redo only what
changed, in minutes. Then the finished image is exported into an image
of its own, and the harness built on top of it:

```bash
docker run --rm -v rdkb-work:/work rdkb-build export | docker build -t rdkb-image -
docker build -t rdkb-harness harness/rdkb/
```

## Run

```bash
docker run -d --name rdkb \
  -e ACS_URL=http://your-acs:7547/ \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  rdkb-harness
```

There is no KVM for an Arm guest on an x86 host, so QEMU emulates the
CPU; it needs no `/dev/kvm`. `docker logs -f rdkb` shows the serial
console, then an `rdkb-harness: ready` line once the device is
configured, a few minutes after start.

The device's disk lives in the `/var/lib/rdkb` volume: a restart with it
is a power cycle, a fresh volume a factory-new device.

## Environment

| Env | Sets | Default |
|-----|------|---------|
| `MAC` | LAN MAC address. The serial number derives from it: `52:54:00:cc:00:01` reports `SN525400CC0001` | `52:54:00:12:34:56` |
| `SERIAL` | `DeviceInfo.SerialNumber`, in place of the one from `MAC` | from `MAC` |
| `MODEL_NAME` | `DeviceInfo.ModelName` | `RDK-B` |
| `ACS_URL` | TR-069 ACS URL. Unset, the TR-069 client is disabled | unset |
| `ACS_USERNAME` / `ACS_PASSWORD` | ACS credentials | empty |
| `INFORM_INTERVAL` | Periodic inform seconds | 60 |
| `USP_BROKER` | MQTT broker host. Unset, the USP agent keeps RDK-B's example configuration | unset |
| `USP_BROKER_PORT` | Broker port | 1883 |
| `USP_MQTT_VERSION` | MQTT protocol version | 3.1.1 |
| `USP_ENDPOINT_ID` | The agent's endpoint id | `os::<OUI>-<serial>` |
| `USP_CONTROLLER_ID` | The Controller's endpoint id | `self::controller` |
| `USP_MQTT_USERNAME` / `USP_MQTT_PASSWORD` | Broker credentials | the endpoint id / empty |
| `CPUS` / `MEMORY` | vCPUs and MiB of RAM | 4 / 2048 |

The manufacturer and OUI are compiled in, not set at run time: RDK-B's
data model reports the values in its vendor header. The build sets them
from `RDKB_MANUFACTURER` and `RDKB_OUI` (defaults `RDK-B` and `525400`,
QEMU's OUI), passed with `-e` to the build container.

## What the harness changes

RDK-B builds for its reference board as published, except:

- **No Rust.** An A/B update tool for Arm boards, the EasyMesh agent
  and an example program are the image's only Rust, and they pull the
  Rust, LLVM and clang toolchains into the build. They are left out.
- **One header pinned back.** At the pinned revisions, RDK-B's WiFi HAL
  interface has dropped a field that the board's WiFi HAL still uses;
  the build takes the interface from the commit before.
- **Identity.** The board reads its serial number and model from the
  devicetree, and QEMU's virtual board has neither, so the harness
  installs a unit that mounts a copy of the devicetree with both set
  before the data model starts. It survives a reboot.
- **A credential store.** RDK-B keeps the ACS password through
  `rdkconfig`, which is a stub outside the platforms that provide secure
  storage: every save fails, and the TR-069 client falls back to a
  password it generates. The build replaces the stub with one that keeps
  credentials as files in `/nvram/.keys`, readable only by their owner,
  and adds the `SaveConfigFile` name the client calls it by. Not for a
  production image.
- **The TR-069 client's outbound interface.** It binds to `erouter0`,
  the WAN interface on cable gateways; the harness sets it to the WAN
  this board brings up.
- **The USP agent's factory reset file**, which ships as a STOMP
  example, is replaced with the MQTT settings above.
- **`strace`** is added to the image, for looking inside from the
  console.

## Authenticating with an ACS

RDK-B's TR-069 client crashes on a digest challenge that names its
algorithm unquoted, `algorithm=MD5`, which is valid HTTP. It restarts
and crashes again on its next Inform, so it never completes a session.
A challenge with the algorithm quoted, or with none (MD5 is the
default), works. An ACS can be checked against this harness before a
real RDK-B gateway finds it.

## The console

`rdkctl` runs a command on the device's console from outside it:

```bash
docker exec rdkb rdkctl run "obuspa -c get Device.DeviceInfo."
docker exec rdkb rdkctl run "dmcli eRT getv Device.ManagementServer.URL"
docker exec rdkb rdkctl run "tail -20 /rdklogs/logs/TR69log.txt.0"
```

RDK-B keeps a log per component under `/rdklogs/logs/`.

## Limitations

- **Control plane only**, as above: no radios, no app installs.
- **Slow to boot.** The CPU is emulated, so a boot takes minutes, and
  the harness is for a handful of devices, not a fleet. cpe-sim is the
  tool for scale.
- **Arm, not x86.** The image is built for 64-bit Arm.
