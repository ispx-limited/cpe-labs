# USP Services: an App's Data Model on a Real Gateway

A gateway that runs containers runs third-party apps, and an app usually
has something to show for itself: lights, a thermostat, a probe's
readings. TR-369 (USP 1.3) gives such an app a way to add that to the
gateway's data model. The app runs a small USP agent of its own, a USP
Service, connects to the gateway's USP Broker and registers the objects
it provides. From then on a Controller reads, writes and subscribes to
them through the gateway's own agent as though the gateway had always
had them.

The connection is inside the device. TR-369 describes the Unix Domain
Socket MTP for it and recommends well-known Broker socket paths,
`/var/run/usp/broker_agent_path` and `/var/run/usp/broker_controller_path`,
while allowing a gateway its own; prplOS uses those paths. `usp-service`
speaks that MTP, so it reaches a Broker that offers one.

`usp-service` is that half of an app, driven by an app manifest. It loads
a manifest (the same `parameters`, `objects` and `generators` syntax as
[Software Modules](software-modules.md)), registers the objects the
manifest declares under `Device.`, and answers the Broker's Get, Set,
Add, Delete, GetInstances, GetSupportedDM and subscriptions for them,
with the manifest's generators moving their values. Packaged as an
image, it is a vendor app's data model running for real, on a gateway
that accepts it the way it would accept the vendor's own.

## Build

`Dockerfile.usp-service` packages any manifest:

```bash
docker build --platform linux/amd64 -f Dockerfile.usp-service \
  --build-arg MANIFEST=apps/oriel-home.yaml -t oriel-home:1.0.0 .
```

`apps/oriel-home.yaml` is the example: Oriel Home, lighting and heating
from a fictional vendor, adding `Device.X_ORIEL_Home.` with two lights
and a thermostat whose temperature drifts.

The image runs as root inside the container. A gateway runs each
container in a user namespace that maps only its root, so the usual
non-root image user is not mapped and the container cannot start.

## Configuration

| Flag | Env | Default |
|------|-----|---------|
| `--manifest` | `USP_SERVICE_MANIFEST` | `/app/manifest.yaml` |
| `--socket` | `USP_SERVICE_SOCKET` | `/run/usp/broker_controller_path`, the Broker's Controller socket, where a Service registers |
| `--endpoint-id` | `USP_SERVICE_ENDPOINT_ID` | `proto::<app name>` |
| `--register` | `USP_SERVICE_REGISTER` | every object the manifest declares directly under `Device.`, comma separated |
| `--log-level` | `USP_SERVICE_LOG_LEVEL` | `info` |

It logs to stderr and, when the container has one, to `/dev/log`:
a gateway's container runtime usually discards a container's stdout.
On prplOS the lines land in `/lcm/cthulhu/syslog/<container id>/messages`,
where the registration, the Broker's first GetSupportedDM and every
request after it can be read.

The connection to the Broker is redialled whenever it drops, and the
Service registers again on each new connection, since a Broker forgets
its Services when one goes.

## On the prplOS harness

The [prplOS harness](prplos.md) runs real firmware with a real USP
Broker, so it is the place to see an app registered end to end. prplOS
does not give a container the Broker's sockets on its own: the install
asks for them with a `HostObject` argument that binds the gateway's
`/var/run/usp` into the container.

```
Device.SoftwareModules.InstallDU(
  URL="docker://registry.lab/oriel/oriel-home:1.0.0",
  UUID="...",
  ExecutionEnvRef="generic",
  Username="...", Password="...",
  HostObject=[{Source="/var/run/usp", Destination="/run/usp", Options="type=mount,bind,create=dir"}])
```

`create=dir` matters: the container gets a fresh `/run`, and without it
the mount point does not exist and the container fails to start. Over
USP, `HostObject` is one more input argument of the `InstallDU()`
command, its value the list as written above.

Once the execution unit is `Active`, the gateway's agent serves the
app's objects:

```bash
docker exec prplos prplctl run "obuspa -c get Device.X_ORIEL_Home."
docker exec prplos prplctl run "obuspa -c set Device.X_ORIEL_Home.Light.1.On true"
docker exec prplos prplctl run "tail /lcm/cthulhu/syslog/*/messages"
```

A Controller sees the same through the gateway's agent, and a
ValueChange subscription on a Service's parameter is relayed by the
Broker like any other.

One thing a Controller has to know for itself: prplOS leaves the
execution unit's `References` empty for an app registered this way, so
nothing in the software modules tables says which objects the app added.
A Controller that discovers an app's objects from `References` needs
them from elsewhere, such as its own catalogue of the app.

## On the OpenWrt harness

The [OpenWrt harness](openwrt.md) runs the same image on a second
gateway stack: obuspa as the USP Broker, swmodd installing the app and
crun running it. Every container there gets the Broker's sockets at
`/run/usp`, so the install takes no `HostObject`; it names the
execution environment by path:

```
Device.SoftwareModules.InstallDU(
  URL="docker://registry.lab/oriel/oriel-home:1.0.0",
  UUID="...",
  ExecutionEnvRef="Device.SoftwareModules.ExecEnv.1",
  Username="...", Password="...")
```

The app registers with obuspa as `proto::oriel-home`, and the gateway's
agent serves `Device.X_ORIEL_Home.` as on prplOS. swmodd does not
implement the execution unit's `References`, so here too a Controller
learns the app's objects from its own catalogue.

## Limitations

- Commands and events: the manifest has no syntax for them, so a
  Service registers parameters and objects only, and an Operate on one
  of its paths fails.
- Instances the app creates of its own accord are the manifest's;
  generators move values, they do not add or remove rows.
