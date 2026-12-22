# Emulated Gateway: RDK-B

This harness runs RDK-B, the broadband stack RDK Central publishes, on
its reference board for Arm virtual machines, booted under QEMU inside a
container. Its TR-069 client, its USP agent and its TR-181 data model
are the ones RDK-B ships.

It is for the **TR stack and the control plane**: TR-069 and TR-369
sessions, the data model, provisioning, firmware and parameter work,
telemetry, and installing apps as USP Services. It is not a model of an
RDK-B gateway's data plane or radios:

- There is no Wi-Fi hardware, so nothing under `Device.WiFi.`
  describes a real radio or client.
- The LAN, WAN and VLAN managers run, but against two virtual NICs, not
  a switch or a modem.

| Part | Component | What it does here |
|------|-----------|-------------------|
| TR-069 client | `CcspTr069PaSsp` | CWMP sessions with the ACS |
| TR-369 agent | `obuspa` with RDK's vendor plugin (`usp-pa`) | The USP agent, and the USP Broker on its Unix domain sockets |
| Data model | `CcspPandMSsp` and the other CCSP components, over `rbus` | Serves TR-181 to both agents |
| Software modules | `dsm` | `Device.SoftwareModules.`: fetches an app over HTTP and runs it with Dobby |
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
| `WAN_IFACE` / `WAN_VLAN` | Put the WAN port on a real segment, behind a BNG: see [A gateway behind a real BNG](behind-a-bng.md) | unset |
| `HOME_DEVICE` | `1` puts a device on the gateway's LAN, as on the [prplOS harness](prplos.md#a-device-in-the-home). Needs `--cap-add NET_ADMIN --device /dev/net/tun` | unset |
| `HOME_MAC` | The home device's MAC address | `02:00:00:00:00:10` |
| `HOME_NAME` | The host name it sends in DHCP | `Pixel-8` |
| `HOME_VENDOR_CLASS` | The vendor class it sends in DHCP; empty sends none | `android-dhcp-14` |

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
  example, is replaced with the MQTT settings above and the Broker's two
  Unix domain sockets. The agent then sends an `OnBoardRequest`, since
  its fresh database holds none of the Controller's subscriptions.
- **Software module commands.** The USP agent is built with the option
  RDK's apps layer sets (`INCLUDE_LCM_DATAMODEL`), without which it
  reads `Device.SoftwareModules.` but never hands `InstallDU()` or
  `Uninstall()` to `dsm`.
- **`dsm`, by two patches.** At this revision it never publishes
  `DUStateChange!`, ignores the UUID an install names, leaves an
  installed app stopped, refuses to uninstall one that runs, never
  answers `Update()`, and takes `ExecutionEnvRef` as an environment's
  name where TR-181 gives its path, failing an install that names the
  path without reporting anything. The patches, in `meta-cpe-labs`,
  make each behave as TR-181 describes. `Update()` stops the app,
  removes the package installed from the old URL and installs the new
  one into the same environment; since `dsm` keeps a package by its
  URL, the deployment unit comes back as a new instance.
- **PandM's parental control tables**, by a source patch. A row added
  to them reaches syscfg only when its parameters commit, and deleting
  a row asked syscfg to delete it too, which fails for one syscfg has
  never seen. So a row whose parameters were refused could not be
  deleted by anyone, not even the USP agent rolling back the refused
  Add, and stayed for good. A row never committed is now only taken out
  of memory.
- **`strace`** is added to the image, for looking inside from the
  console.
- **Container networking that survives the firewall.** Dobby routes a
  container out of the interfaces in `/etc/dobby.json`, which names
  `eth0`; the harness names this board's WAN. Utopia's firewall rebuilds
  every table from syscfg and sysevent whenever it restarts, a DHCP
  change is enough, and that dropped the rules Dobby adds for a
  container and cut it off. The harness gives the same rules to the
  firewall through its own rule pools (`NatFirewallRule`,
  `GeneralPurposeFirewallRule`), from a unit that runs at every boot.
- **`XDNS_ENABLE=true`** in `/etc/device.properties`, a board property
  RDK-B broadband builds set. Without it dnsmasq starts without the
  XDNS options, and `Device.X_RDKCENTRAL-COM_XDNS.`, which sends the
  home's DNS to a resolver such as an app's, has no effect.
- **The parental control tables over USP.** The USP agent's config
  exposes `ManagedSites`, `ManagedServices` and `ManagedDevices` with
  only their switches and entry counts, so nothing could add a blocked
  site, service or device over USP. The build lists `BlockedSite.{i}.`,
  `Service.{i}.` and `ManagedDevices.Device.{i}.` with their
  parameters, and the harness adds each line an image lacks at boot.
- **Dobby's stop**, by a patch. Dobby asked a container to stop with
  SIGTERM and killed it half a second later, so an app had no time to
  undo what it had set on the gateway. It now waits 30 seconds, as
  crun on the OpenWrt harness does.

## Installing apps

RDK-B's software module manager, `dsm`, does not pull images from a
registry. It fetches a tar of an OCI bundle over HTTP, with
`config.json` and `rootfs` at its top level, and runs it with Dobby, so
an app ships to this gateway as its own build. `app-bundle.sh` makes one
from an app manifest, for 64-bit Arm, with the Broker's sockets mounted
where the USP Service looks for them:

```bash
harness/rdkb/app-bundle.sh apps/oriel-home.yaml oriel-home.tar
```

Serve it over HTTP under a dotted name: `dsm` refuses a URL whose host
has no domain, such as a bare Docker service name. An IP address does
not work either: the request stays `Requested` in
`Device.LocalAgent.Request.` and nothing is fetched. It fetches over
plain HTTP only: an `https://` URL fails with "Local install not
implemented". The execution environments are named `default`, `test`
and `user`, and an install names one, by its name or its path
(`Device.SoftwareModules.ExecEnv.1`):

```
Device.SoftwareModules.InstallDU(
  URL="http://apps.lab:8080/oriel-home.tar",
  UUID="...",
  ExecutionEnvRef="default")
```

The deployment unit reports `Installed`, its execution unit starts and
reports `Active`, and `DUStateChange!` completes the install. The app
then registers its objects with the Broker like any USP Service (see
[USP Services](usp-services.md)). `Uninstall()` stops a running app
before removing it.

Three things `dsm` does that an install has to allow for:

- It keeps a package by its URL. Installing again from the same URL
  uses the package it already has, not what the URL serves now, so a
  new build needs a new URL.
- A download that fails is still reported `Installed`, with no
  execution unit. Check that the execution unit exists and is `Active`.
- An execution unit is sometimes left `Idle` after an install.
  `SetRequestedState(RequestedState=Active)` starts it.

An app that sends the home's DNS through XDNS sets
`Device.DeviceInfo.X_RDKCENTRAL-COM_EnableXDNS` first, then
`Device.DeviceInfo.X_RDKCENTRAL-COM_RFC.Feature.AvoidUnNecesaryXDNSretries.Enable`,
which is refused before XDNS is on. Without the second, dnsmasq 2.93
keeps forwarding to its usual servers.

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

- **No data plane**, as above: no radios, and the network managers run
  against virtual NICs.
- **Apps are Arm builds in dsm's format**, a tar served over HTTP, not
  the registry image the other emulated gateways pull.
- **Slow to boot.** The CPU is emulated, so a boot takes minutes, and
  the harness is for a handful of devices, not a fleet. cpe-sim is the
  tool for scale.
- **Arm, not x86.** The image is built for 64-bit Arm.
