# A gateway behind a real BNG

By default an emulated gateway's WAN is QEMU's user networking: NAT to
whatever the container can reach, and not a link a BNG could serve.
With `WAN_IFACE` the prplOS and RDK-B harnesses put the gateway's WAN
port on one of the container's interfaces instead, through a tap and a
bridge. The gateway's own DHCP client then takes its lease from whatever
serves that segment, exactly as a gateway on a fibre or copper line
would: a BNG's IPoE sessions, VLANs, address pools and all.

| Env | Sets | Default |
|---|---|---|
| `WAN_IFACE` | The container interface the gateway's WAN port is put on. Its own address is removed | unset: QEMU user networking |
| `WAN_VLAN` | Tags on the way out, as an access node adds them: `100` for one, `100.7` for a stack, outer first, all 802.1Q | untagged |

Both need `--cap-add NET_ADMIN --device /dev/net/tun` (and `/dev/kvm`
for prplOS). The harness waits up to 30 seconds for the interface, so a
containerlab node whose links are wired after it starts works.

## The MTU

Each tag adds 4 bytes to a full-size frame from the gateway, and a frame
too big for the link is dropped without a word: pings pass and
downloads stall. With `WAN_VLAN` the harness raises `WAN_IFACE` to fit
(1508 for two tags). The far end of the link has to carry the same, the
BNG's port included.

## With containerlab

The gateway is a `linux` node like any traffic generator. This puts an
RDK-B gateway on a BNG's access port as the subscriber of a QinQ
circuit, S-VLAN 100 and C-VLAN 7:

```yaml
    gw:
      kind: linux
      image: rdkb-harness
      cap-add: [NET_ADMIN]
      devices: [/dev/net/tun]
      env:
        WAN_IFACE: eth1
        WAN_VLAN: "100.7"
  links:
    - endpoints: [bng:eth1, gw:eth1]
      mtu: 1600
```

Several gateways on one access port go through a `bridge` node, each on
its own circuit. Run against [osvbng](https://github.com/veesix-networks/osvbng)
this way, an RDK-B gateway on `100.7` and a prplOS gateway on `100.8`
each got an IPoE session, a lease from the BNG's pool and a default
route through it, and reached servers on the BNG's core side.

## What the gateway needs from the far side

Everything a real line would give it: DHCP for its lease, and DNS for
any name it is told to fetch. On RDK-B an app's bundle URL needs a host
name with a dot in it (see [RDK-B](rdkb.md#installing-apps)), and the
firmware rewrites `/etc/hosts`, so the name has to resolve through the
DNS server its lease names.
