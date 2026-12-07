# prplOS harness

Real gateway firmware in a container: the prpl Foundation's prplOS
x86-64 image booted under QEMU, with its own TR-069 client, its own
USP agent and its own container runtime, pointed at your ACS. Where
cpe-sim imitates a software module install, this one pulls the image,
starts it in LXC and reports what really happened.

```bash
docker build -t prplos-harness harness/prplos/

docker run -d --name prplos --device /dev/kvm \
  -e ACS_URL=http://your-acs:7547/ \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  prplos-harness
```

The full guide, including identity, installing apps and the
limitations, is at [docs/guides/prplos.md](../../docs/guides/prplos.md).
