# Chipset harness

A simulated gateway whose Wi-Fi is read through its chipset's own
command line tools: `wl` and `acs_cli2` for Broadcom, `iw` for a Qualcomm
radio on the mainline ath11k driver. It is for running an agent that
lives on a gateway and reads those tools, with no hardware. The home
behind the tools is the one cpe-sim simulates, so clients come and go
and counters climb.

```bash
docker build -f harness/chipset/Dockerfile -t chipset-harness .

docker run -d --name gateway --cap-add NET_ADMIN -e CHIPSET=broadcom-wl chipset-harness
docker exec gateway wl -i wl1 chanim_stats
```

The full guide, including running an agent in it and the limitations,
is at [docs/guides/chipset.md](../../docs/guides/chipset.md).
