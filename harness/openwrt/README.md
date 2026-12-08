# OpenWrt harness

An OpenWrt gateway built here and booted under QEMU: OpenWrt 24.10 for
x86-64 with the iopsys feed's open-source TR-069 and TR-369 stack
(bbfdm, obuspa as USP agent and Broker, icwmp, swmodd), apps run as OCI
containers under crun. `docker build` compiles the stack with the
OpenWrt SDK and assembles the image; nothing is built on the host.

```bash
docker build -t openwrt-harness harness/openwrt/

docker run -d --name openwrt --device /dev/kvm \
  -e ACS_URL=http://your-acs:7547/ \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  openwrt-harness
```

The full guide, including what the build changes and why, is at
[docs/guides/openwrt.md](../../docs/guides/openwrt.md).
