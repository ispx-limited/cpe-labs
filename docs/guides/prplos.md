# Emulated Gateway: prplOS

cpe-sim imitates a CPE, and the icwmp harness runs a real TR-069 client
on a borrowed userland. The prplOS harness goes one step further and
runs a whole gateway: the prpl Foundation's prplOS firmware for x86-64,
booted under QEMU inside a container, with one plugin patched (see
[What the harness changes](#what-the-harness-changes-on-the-device)). Its TR-069 client,
its USP agent (obuspa) and its container runtime are the ones that
ship on prplOS hardware.

Reach for it when the question is about what the firmware does rather
than what the protocol allows:

- An app vendor checking that their container installs, starts and
  reports through an ACS before they touch a lab unit.
- An ACS checking its USP software module flow (`InstallDU`, the
  `DeploymentUnit` and `ExecutionUnit` tables, `DUStateChange!`)
  against an agent nobody wrote for it.
- Onboarding, discovery and fault handling against a TR-181 tree that
  real daemons serve.

For scale, vendor quirks you control and anything that has to run a
thousand times, cpe-sim remains the tool.

## Build and run

```bash
docker build -t prplos-harness harness/prplos/

docker run -d --name prplos --device /dev/kvm \
  -e ACS_URL=http://your-acs:7547/ \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  prplos-harness
```

The build downloads the prplOS 5.2.1 image (about 200MB) and checks
it against a pinned digest. `docker logs -f prplos` shows the device's
serial console, then a `prplos-harness: ready` line once the device is
configured, typically a minute and a half after start. Without
`/dev/kvm` the harness falls back to software emulation, which works
and is several times slower.

The device's disk lives in the `/var/lib/prplos` volume. Restarting the
container keeps it, installed apps included, the way a power cycle
would; a fresh volume is a factory-new device.

## Environment

| Env | Sets | Default |
|-----|------|---------|
| `MAC` | LAN MAC address. prplOS derives its OUI and serial number from it: `52:54:00:aa:00:01` reports OUI `525400` and serial `SN525400AA0001` | `52:54:00:12:34:56` |
| `MANUFACTURER` / `MODEL_NAME` | The SMBIOS vendor and product. prplOS reports the product as `ModelName` and the two, lowercased and joined, as `Manufacturer` | QEMU's own |
| `ACS_URL` | TR-069 ACS URL. Unset, the TR-069 client is disabled | unset |
| `ACS_USERNAME` / `ACS_PASSWORD` | ACS credentials | empty |
| `INFORM_INTERVAL` | Periodic inform seconds | 60 |
| `USP_BROKER` | MQTT broker host. Unset, the USP agent keeps prplOS's own configuration | unset |
| `USP_BROKER_PORT` | Broker port | 1883 |
| `USP_MQTT_VERSION` | MQTT protocol version | 3.1.1 |
| `USP_ENDPOINT_ID` | The agent's endpoint id | `os::<OUI>-<serial>` |
| `USP_CONTROLLER_ID` | The Controller's endpoint id | `self::controller` |
| `USP_MQTT_USERNAME` / `USP_MQTT_PASSWORD` | Broker credentials | the endpoint id / empty |
| `REGISTRY_INSECURE` | `1` stops the device verifying registry TLS certificates, for a lab registry with a self-signed one | unset |
| `DISK_SIZE` | Size of the device's disk, which bounds how many images it can hold | 4G |
| `CPUS` / `MEMORY` | vCPUs and MiB of RAM | 2 / 2048 |
| `WAN_IFACE` / `WAN_VLAN` | Put the WAN port on a real segment, behind a BNG: see [A gateway behind a real BNG](behind-a-bng.md) | unset |
| `HOME_DEVICE` | `1` puts a device on the gateway's LAN: see [A device in the home](#a-device-in-the-home). Needs `--cap-add NET_ADMIN --device /dev/net/tun` | unset |
| `HOME_MAC` | The home device's MAC address | `02:00:00:00:00:10` |
| `HOME_NAME` | The host name it sends in DHCP | `Pixel-8` |
| `HOME_VENDOR_CLASS` | The vendor class it sends in DHCP; empty sends none | `android-dhcp-14` |

Both protocols can be on at once; the device then has a TR-069 session
and a USP agent over one data model, as a dual-stack gateway would.

USP runs over MQTT with topics `usp/v1/agent/<endpoint-id>` and
`usp/v1/controller/<endpoint-id>`, the same layout as cpe-sim's agent
(see [USP Agent](usp.md)).

The agent sends an `OnBoardRequest` once the broker accepts it. This
agent holds `Boot!` back for up to ten minutes after it starts
(`Device.LocalAgent.X_VANTIVA-COM_PreConnectTimeout`), so a Controller
that only onboards on `Boot!` sees the device late.

## Installing apps

prplOS installs apps as OCI images pulled from a registry. The URL a
Controller passes is a registry reference with the `docker://` scheme,
not a download link:

```
Device.SoftwareModules.InstallDU(
  URL="docker://registry.gitlab.com/prpl-foundation/prplos/prplos/prplos/lcm-test-x86-64:prplos-v1",
  UUID="8e2ec7c2-4a8f-5ff1-b241-f2c0e275868f",
  ExecutionEnvRef="generic")
```

`generic` is the execution environment prplOS ships, an LXC runtime.
The image is pulled, unpacked, and started as an unprivileged
container; `DeploymentUnit.{i}` reports `Installed` and
`ExecutionUnit.{i}` reports `Active` while it runs.

Your own image works the same way, with three things the image puller
insists on:

- **HTTPS only.** The puller (rlyeh) never falls back to plain HTTP,
  so a lab registry needs a certificate. A self-signed one is fine with
  `REGISTRY_INSECURE=1`.
- **A dotted registry name or an address.** As in Docker's own
  reference rules, a first path component without a dot is read as a
  Docker Hub namespace, and here that holds even with a port:
  `docker://registry:5000/probe` is fetched from
  `registry-1.docker.io`. Give the registry a network alias such as
  `registry.lab`.
- **`linux/amd64`**, since this is an x86-64 gateway.

An app that adds to the gateway's data model registers it with the
gateway's USP Broker as a USP Service; [USP Services](usp-services.md)
packages an app manifest that way and shows the install that gives the
container the Broker's socket.

Make the entrypoint a file in the image. A `CMD` that ran a shell
one-liner through `sh -c` exited with status 2 as soon as it started,
where the same loop in a script runs.

```bash
docker network create lab
mkdir certs
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=registry.lab" \
  -addext "subjectAltName=DNS:registry.lab" -keyout certs/key.pem -out certs/cert.pem
docker run -d --name registry --network lab --network-alias registry.lab \
  -v "$PWD/certs:/certs:ro" -e REGISTRY_HTTP_ADDR=0.0.0.0:443 \
  -e REGISTRY_HTTP_TLS_CERTIFICATE=/certs/cert.pem -e REGISTRY_HTTP_TLS_KEY=/certs/key.pem \
  registry:2

docker build --platform linux/amd64 -t probe:1.0.0 .
docker run --rm --network lab -v /var/run/docker.sock:/var/run/docker.sock \
  quay.io/skopeo/stable copy --dest-tls-verify=false \
  docker-daemon:probe:1.0.0 docker://registry.lab/probe:1.0.0

docker run -d --name prplos --network lab --device /dev/kvm \
  -e REGISTRY_INSECURE=1 -e USP_BROKER=your-broker \
  prplos-harness
```

Then install `docker://registry.lab/probe:1.0.0` through your ACS.

## A device in the home

Without it, the gateway's LAN port is QEMU user networking and nothing
on it behaves like a device in a home. With `HOME_DEVICE=1` the LAN port
is a real Ethernet segment with one device on it, which takes a lease
from the gateway's DHCP server the way a phone does. Anything run with
`home` is that device: its traffic goes out of the LAN port and is
routed, filtered and translated by the firmware.

```bash
docker run -d --name prplos --device /dev/kvm \
  --cap-add NET_ADMIN --device /dev/net/tun \
  -e HOME_DEVICE=1 prplos-harness

docker exec prplos home curl -s http://example.com/
docker exec prplos home ping -c 3 192.168.1.1
```

`docker logs prplos` shows `home device ... has 192.168.1.2/24 from the
gateway` once it has a lease. The gateway records it as any device:
`Device.Hosts.Host` gets its MAC, its address and the host name it sent.

It is what to test against when an app's effect is on the home rather
than in the data model: an access rule that should block the device, a
page the home should reach, a filter on its DNS. On prplOS 5.2.1:

- A `Device.Hosts.AccessControl` row with `AccessPolicy` `Deny` blocks
  the device from the internet at once, as a firewall rule on its MAC,
  and leaves it the gateway. Under `Deny` a schedule is ignored, as
  TR-181 says.
- Under `Allow`, each `Schedule` row is a time the device may be online,
  and outside every row it is blocked.
- An app installed with `NetworkConfig` `AccessInterfaces` `Lan` is
  reachable from the device at its container address. Adding
  `PortForwarding` (`Interface`, `ExternalPort`, `InternalPort`,
  `Protocol`) to `NetworkConfig` also makes it reachable at the gateway's
  own LAN address, which is the one to give people.

The device is a user of the harness container, not a namespace of its
own, which keeps the privileges it needs to `NET_ADMIN`: `home` runs a
command as that user, and that user's traffic alone is routed out of
the LAN port. Names are looked up by the harness container's resolver,
so lab services resolve by name; the DNS servers the gateway handed out
are in `/run/prplos/home-resolv.conf`. It is one wired device: no Wi-Fi,
and nothing is announced over mDNS.

## The console

`prplctl` runs a command on the device's console from outside it, which
is the quickest way to see what the firmware thinks happened:

```bash
docker exec prplos prplctl run "ubus-cli 'SoftwareModules.ExecutionUnit.*.Status?'"
docker exec prplos prplctl run "lxc-ls --fancy"
docker exec prplos prplctl run "logread | grep -E 'rlyeh|cthulhu' | tail -20"
```

The system log is a small ring that the mesh agent fills within
seconds, so read it right after the event, or stream it to a file
first: `prplctl run "(logread -f > /tmp/all.log &)"`. A failed pull
gives its reason there (the registry URL it tried and the curl
error); the ACS only sees the fault code.

`ubus-cli` reads and writes the TR-181 tree the agents serve, without
the `Device.` prefix. `obuspa -c get Device.LocalAgent.` reads the USP
agent's own objects.

## What the harness changes on the device

Everything else is prplOS as released. These are changed at boot,
because the stock behaviour breaks the harness rather than describing
a gateway:

- **No ptys in containers.** prplOS runs each container unprivileged
  with a single mapped uid and gid, and its LXC (5.0.3) mounts the
  container's `/dev/pts` with `gid=5`, which that mapping cannot
  express. Every container fails to start with "Failed to prepare new
  devpts instance". The harness sets `lxc.pty.max` and `lxc.tty.max`
  to 0, which skips that mount. Containers start; an app that needs a
  pty inside its own container will not.
- **DNS rebinding exceptions.** The device's resolver drops answers in
  private address ranges, which is every container network. The
  networks the harness container is attached to are added as
  exceptions; the protection stays on for everything else.
- **The TR-069 ACS by address.** This build's TR-069 client resolves
  the ACS name and never reads the answer, which sits in its socket
  until the lookup times out. For an `http://` ACS URL the harness
  resolves the name itself and gives the client the address. An
  `https://` URL is passed through unchanged, since the certificate is
  checked against the name, and the client will not reach it unless
  the URL already holds an address.
- **PacketInterception's socket**, by a patch. The plugin hands an app
  the packets it asks for on a Unix socket it creates with its process
  umask, which only its own user can connect to, so an app in an
  unprivileged container could not use it at all. The harness builds
  the plugin at the version prplOS 5.2.1 ships (packet-interception
  v0.11.1) with a `Mode` parameter added to
  `PacketInterception.CommunicationConfig.Socket.{i}.`, the octal
  permissions given to the socket each time it is created, and installs
  it at the first boot. The build is in `harness/prplos/packet-interception/`.
- **The software module manager after Cthulhu restarts.** The pty change
  restarts Cthulhu, and timingila can lose the execution environments
  it read from it, after which an install fails with "Unknown Execution
  Environment". The harness restarts timingila too and waits for
  `generic` to be back.
- **Nothing typed into GRUB.** The harness waits for Linux's console
  before it sends anything: on a loaded host GRUB's menu is still up
  when the first command arrives, and a key there drops GRUB to its
  command line, where the device never boots.
- **The USP Controller.** The shipped agent points at a STOMP test
  Controller. The harness replaces it with the MQTT Controller from the
  environment and keeps the agent's Unix domain sockets, which is where
  USP Services inside containers register their data models.

## Limitations

- **x86-64 only.** prplOS publishes no ARM image that runs under
  QEMU's generic machine, so apps must be built for `linux/amd64`. An
  ARM build of the same app will not start here.
- **Simulated radios.** The image loads `mac80211_hwsim`, so the Wi-Fi
  stack and the mesh agent run against two emulated radios and the
  `WiFi` tree is populated. There is no RF: no neighbours, no
  interference, no stations unless you create them.
- **Apps install over USP, not TR-069.** This build's TR-069 client
  answers a schema-valid `ChangeDUState` (one `Operations` element per
  operation, typed by `xsi:type`) with 9003 "Operations is mandatory":
  it looks for a namespace-qualified `cwmp:Operations`, which
  `cwmp-1-2.xsd` does not use. Sent that way instead, the request gets
  past the parser and fails with 9002 when the client hands it to the
  container runtime. The same runtime installs and starts apps over USP.
- **Connection requests do not reach the device.** It sits behind
  QEMU's user-mode NAT, so a TR-069 ACS reaches it on the periodic
  inform only. USP is unaffected, since the agent holds its own broker
  connection.
- **One device in the home at most**, wired, and only with
  `HOME_DEVICE=1`. Without it the LAN has no device on it.
- **Not a hardware test.** The firmware is real; the silicon is not.
  Vendor Wi-Fi drivers, offloads and anything a chipset SDK provides
  are absent, so an app that reads them needs a stand-in here and a
  real unit for the final word.
