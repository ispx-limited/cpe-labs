# RDK-B harness

RDK-B 2026Q1 on its reference board for Arm virtual machines, built
here and booted under QEMU, with RDK-B's own TR-069 client, USP agent
and TR-181 data model pointed at your ACS. It is for testing the TR
stack and control plane; it has no radios and does not install apps.

```bash
docker build -t rdkb-build harness/rdkb/build/
docker run --rm -v rdkb-work:/work rdkb-build
docker run --rm -v rdkb-work:/work rdkb-build export | docker build -t rdkb-image -
docker build -t rdkb-harness harness/rdkb/

docker run -d --name rdkb \
  -e ACS_URL=http://your-acs:7547/ \
  -e USP_BROKER=your-broker -e USP_CONTROLLER_ID=self::your-controller \
  rdkb-harness
```

The full guide, including what the build changes and the limitations,
is at [docs/guides/rdkb.md](../../docs/guides/rdkb.md).
