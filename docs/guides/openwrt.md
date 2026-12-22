# Emulated Gateway: OpenWrt

The [prplOS harness](prplos.md) boots firmware someone else built. This
one builds the firmware too: OpenWrt 24.10 for x86-64 with the
open-source TR-069 and TR-369 stack from the iopsys feed, assembled
inside `docker build` and booted under QEMU. It shows an integrator
what an OpenWrt gateway needs to take apps from an ACS, and it is the
second gateway the same app image runs on.

| Part | Package | What it does here |
|------|---------|-------------------|
| Data model | `bbfdmd`, `dm-service` | Serves TR-181 to both agents |
| TR-369 agent | `obuspa` | The USP agent, and the USP Broker on its Unix domain socket |
| TR-069 client | `icwmp` | CWMP over the same data model |
| Software modules | `swmodd` | `Device.SoftwareModules.`: pulls OCI images with skopeo, unpacks them with umoci |
| Execution environment | `crun` | Runs each app as an OCI container; the ExecEnv is named `oci` |
| Network data model | `netmngr`, `firewallmngr`, `dhcpmngr`, `dnsmngr`, `hostmngr` | `Device.IP.`, `Device.Firewall.`, `Device.DHCPv4.`, `Device.DNS.` and `Device.Hosts.` over OpenWrt's own configuration |

swmodd's container runner also needs three OpenWrt packages a minimal
image leaves out: `rpcd`, through which swmodd tells the runner about an
install; `ip-full`, for each container's network namespace; and
`script-utils`, for the pty the runner starts a container on. Each
container gets a veth on `br-lan` and a DHCP lease from the gateway.
The LAN port is an empty virtual hub unless `HOME_DEVICE=1` puts a
device on it, so nothing but the gateway hands out addresses there, and
a container's gateway is also its DNS forwarder.

Every input is pinned in the Dockerfile: the OpenWrt release and the
SHA-256 of its SDK and Image Builder, and the iopsys feed commit.
Packages from OpenWrt's packages feed come from the SDK build at the
SDK's pinned feed commit, never from the live repository.

## Build and run

```bash
docker build -t openwrt-harness harness/openwrt/

docker run -d --name openwrt --device /dev/kvm \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  openwrt-harness
```

The first build compiles the stack with the OpenWrt SDK and takes most
of an hour; later builds reuse Docker's cache. `docker logs -f openwrt`
shows the serial console, then an `openwrt-harness: ready` line once
the device is configured, about a minute after start.

The device's disk lives in the `/var/lib/openwrt` volume: a restart
with it is a power cycle, a fresh volume a factory-new device. The root
filesystem is 1 GiB, with about 900 MiB free for apps.

## Environment

| Env | Sets | Default |
|-----|------|---------|
| `MAC` | LAN MAC address. Identity derives from it: `52:54:00:cc:00:01` reports OUI `525400` and serial `SN525400CC0001` | `52:54:00:12:34:56` |
| `MANUFACTURER` / `MODEL_NAME` | `DeviceInfo.Manufacturer`, and `ModelName` and `ProductClass` | `OpenWrt` / `x86-64` |
| `ACS_URL` | TR-069 ACS URL. Unset, the TR-069 client is disabled | unset |
| `ACS_USERNAME` / `ACS_PASSWORD` | ACS credentials | empty |
| `INFORM_INTERVAL` | Periodic inform seconds | 60 |
| `USP_BROKER` | MQTT broker host. Unset, the USP agent has no Controller | unset |
| `USP_BROKER_PORT` | Broker port | 1883 |
| `USP_MQTT_VERSION` | MQTT protocol version | 3.1.1 |
| `USP_ENDPOINT_ID` | The agent's endpoint id, also its MQTT client id | `os::<OUI>-<serial>` |
| `USP_CONTROLLER_ID` | The Controller's endpoint id | `self::controller` |
| `USP_MQTT_USERNAME` / `USP_MQTT_PASSWORD` | Broker credentials | the endpoint id / empty |
| `REGISTRY_INSECURE` | `1` stops the device verifying registry TLS certificates, for a lab registry with a self-signed one | unset |
| `CPUS` / `MEMORY` | vCPUs and MiB of RAM | 2 / 2048 |
| `HOME_DEVICE` | `1` puts a device on the gateway's LAN, as on the [prplOS harness](prplos.md#a-device-in-the-home). Needs `--cap-add NET_ADMIN --device /dev/net/tun` | unset |
| `HOME_MAC` | The home device's MAC address | `02:00:00:00:00:10` |
| `HOME_NAME` | The host name it sends in DHCP | `Pixel-8` |
| `HOME_VENDOR_CLASS` | The vendor class it sends in DHCP; empty sends none | `android-dhcp-14` |

A broker or ACS host without a dot, such as a Docker service name, is
resolved by the harness and given to the device as an address, because
OpenWrt's resolver does not forward such names.

## Installing apps

The execution environment is `Device.SoftwareModules.ExecEnv.1`, named
`oci`. An install names it by path:

```
Device.SoftwareModules.InstallDU(
  URL="docker://registry.lab/oriel/oriel-home:1.0.0",
  UUID="...",
  ExecutionEnvRef="Device.SoftwareModules.ExecEnv.1",
  Username="...", Password="...")
```

swmodd pulls the image with skopeo, so the registry rules are skopeo's:
HTTPS, with `REGISTRY_INSECURE=1` for a self-signed certificate, and a
`linux/amd64` image. Settings reach an app as `EnvVariable.{i}.Key`
and `EnvVariable.{i}.Value`, added to the container's environment.
A container has no `/etc/resolv.conf` unless its image carries one; its
default gateway is the DNS forwarder. Each container gets the USP
Broker's sockets at `/run/usp`, so an app that registers its data model
as a [USP Service](usp-services.md) needs no install argument for it,
unlike on prplOS. Each container may also open unprivileged ICMP sockets
(`net.ipv4.ping_group_range` is set in its own network namespace), so an
app that times round trips by ping gets ping rather than a fallback.

The device's state during an install:

```bash
docker exec openwrt owrtctl run "ubus call bbfdm get '{\"path\":\"Device.SoftwareModules.\"}'"
docker exec openwrt owrtctl run "crun list"
docker exec openwrt owrtctl run "logread | grep -E 'crun|swmodd' | tail"
```

## What the harness changes on the device

The packages are the iopsys feed's, built for stock OpenWrt. These are
the changes, in the build or at boot, each because stock behaviour
breaks the harness rather than describing a gateway:

- **libcurl with OpenSSL.** obuspa selects curl's OpenSSL backend at
  start and aborts without it; OpenWrt builds libcurl for mbedTLS.
- **swmodd's container runner**, by a patch: each container gets the
  Broker's sockets mounted at `/run/usp` and unprivileged ICMP sockets
  in its own network namespace; a lab registry's self-signed
  certificate is accepted when `REGISTRY_INSECURE=1`; and the registry
  login is kept out of the system log, where the runner otherwise
  writes it with each install. It also applies an install's
  `EnvVariable`: at the pinned commit the runner returns before adding
  them on a first install, so the app starts without its settings.
  Adding them reads the container's configuration back, and jshn turns
  the dots of its sysctl names into underscores, which crun refuses, so
  the runner writes the sysctls again from the image's own
  configuration each time.
- **Stopping a container**, by a second patch to the runner and to
  swmodd's `crun` init script. procd stopped a container by signalling
  the runner's shell, which passed nothing on, and the init script then
  killed the container at once, on an uninstall too, so an app never
  had a chance to undo what it had set on the gateway. The runner now
  passes the stop to the container and waits for it, the init script
  allows 30 seconds before a kill, and the container's DHCP client is
  stopped with it: every start had left one running, holding a lease.
- **swmodd's uninstall**, by a source patch: at the pinned commit it
  reads the deployment unit's UUID and status after freeing the
  configuration context that holds them, so its "Installed" check reads
  freed memory and every `Uninstall()` fails. The patch copies both
  first.
- **cgroup v2.** swmodd's legacy cgroups option, on by default, mounts
  a cgroup v1 hierarchy over the kernel's cgroup v2. OpenWrt's kernel
  has no v1 devices controller, so crun could not start a container; the
  build turns the option off, and on cgroup v2 crun filters devices with
  eBPF.
- **Two iopsys tools OpenWrt lacks:** `db`, which reads the board's
  identity from `/etc/board-db`, and `usleep`, which the init scripts
  use while waiting for a service to stop.
- **Identity.** A board's factory data fills `/etc/board-db`; the
  harness writes it from `MAC`, `MANUFACTURER` and `MODEL_NAME`, and
  sets `SoftwareVersion` to the OpenWrt release, without which the
  TR-069 client does not start a session.
- **`/apps`.** swmodd keeps apps on a partition of their own on iopsys
  boards; here it is a directory on the root filesystem.
- **DNS rebinding protection off.** dnsmasq drops answers in private
  ranges, which is every container network, and it can except domains
  but not networks.
- **The network data model.** The iopsys managers for IP, firewall,
  DHCP, DNS and hosts, with what they run on: OpenWrt's iptables
  firewall (fw3) in place of firewall4, which `firewallmngr` does not
  drive, and the full `odhcpd`, which `dhcpmngr` needs. Port triggering
  is left out, as it needs a kernel module OpenWrt does not ship.
- **hostmngr's ARP probes**, by a source patch: it took the sender MAC
  from a copy of `br-lan`'s MAC made at start, before netifd had set
  the bridge's own, and every probe told the devices on the LAN that
  the gateway's address lived at a MAC nothing answered on. Their
  traffic to the gateway was lost until the entry aged out. The patch
  reads the bridge's MAC as each probe is sent.
- **hostmngr's `ScheduleRef`**, by a source patch: it looked
  `Device.Schedules.Schedule.` rows up in a `dmmap_schedules` file
  that this bbfdm no longer writes, so a set of
  `Device.Hosts.AccessControl.{i}.ScheduleRef` succeeded, stored
  nothing and read back empty, and a device allowed only during its
  schedules was allowed at all hours. The patch reads bbfdm's own
  `Schedules` map, and reads `ScheduleRef` back with each schedule
  once: each path came with all the ones before it.
- **hostmngr's firewall script**, by a patch to the feed: it read each
  schedule with `config_load`, which clears the list options of the
  hosts configuration it was walking, so every access control row after
  the first with a schedule got no rules and its device was never
  blocked. The patch reads schedules with `uci get`.
- **The Broker's sockets.** The iopsys configuration has no
  setting for a Unix domain socket, so the harness writes
  `Device.UnixDomainSockets.UnixDomainSocket.1` to obuspa's database at
  `/var/run/usp/broker_controller_path`, the path TR-369 recommends,
  and the agent socket, `broker_agent_path`, as
  `UnixDomainSocket.2` with `Device.LocalAgent.MTP.2` on it, so an app
  can read and write the gateway's data model as a client. Without the
  MTP, obuspa treats a socket as one for Controllers and refuses an
  app's Get.

## Limitations

- **x86-64 only**, as with prplOS: apps are built for `linux/amd64`.
- **No Wi-Fi.** The image has no Wi-Fi driver and no Wi-Fi data model,
  so `Device.WiFi.` is not in the schema.
- **Apps share the root filesystem.** About 900 MiB is free; there is
  no separate apps partition.
- **Not a hardware test.** The software stack is real; the silicon is
  not.
