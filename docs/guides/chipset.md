# Chipset Tools (Broadcom, Qualcomm)

An ACS reads a gateway's Wi-Fi through its data model. An agent that
runs on the gateway reads it from the chipset instead: it runs the
driver's command line tool and parses what the tool prints. Testing such
an agent has meant owning a gateway with the right chipset on it.

The chipset harness is a container with those tools in it. The commands
answer in the text the real ones print, from a home that cpe-sim
simulates, so the numbers move: airtime follows the evening, clients
join and leave, counters climb between two reads.

Two families are answered:

| `CHIPSET` | Tools | Stands for | Where the text comes from |
| --- | --- | --- | --- |
| `broadcom-wl` | `wl`, `acs_cli2` | Broadcom's proprietary driver, `wl` 17.10 | Output captured from gateways, published as the samples of [reflex's `broadcom-wl` pack](https://github.com/ispx-limited/reflex/tree/main/packs/broadcom-wl/samples) |
| `qualcomm-iw` | `iw`, `hostapd_cli` | A Qualcomm radio on the mainline ath11k driver, as OpenWrt 24.10 runs it | `iw`'s and hostapd's source for each line, and the fields ath11k fills in the Linux source. Not captured: see the limitations |

## Build and run

Build from the repository root, since the image holds cpe-sim too:

```bash
docker build -f harness/chipset/Dockerfile -t chipset-harness .

docker run -d --name gateway --cap-add NET_ADMIN -e CHIPSET=broadcom-wl chipset-harness
```

`NET_ADMIN` is for the gateway's interfaces: an agent finds the radios by
looking under `/sys/class/net`, so the container makes one interface per
network, on a bridge as a gateway's are.

Then ask it what a gateway would be asked:

```bash
docker exec gateway ls /sys/class/net
# br-lan  eth0  lo  wl0  wl1  wl1.1

docker exec gateway wl -i wl1 chanim_stats
# version: 4
# chspec  tx      inbss   obss    nocat   nopkt   doze    txop    goodtx  badtx   glitch  badplcp knoise  idle    busy    timestamps
# 149/80  8       3       12      2       30      0       75      6       0       206     11      -91     75      17      540000
```

With `-e CHIPSET=qualcomm-iw` the interfaces are `phy0-ap0`, `phy1-ap0`
and `phy1-ap1`, and the tool is `iw`:

```bash
docker exec gateway iw dev phy1-ap0 survey dump
# Survey data from phy1-ap0
# 	frequency:			5745 MHz [in use]
# 	noise:				-92 dBm
# 	channel active time:		570007 ms
# 	channel busy time:		296403 ms
# 	channel receive time:		216602 ms
# 	channel transmit time:		74100 ms
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `CHIPSET` | `broadcom-wl` | The family: `broadcom-wl` or `qualcomm-iw` |
| `SEED` | none | Passed to cpe-sim as `--seed`, so the same home replays |
| `PROFILE` | `/profile/` | The profile cpe-sim runs. The image carries `example-wifi-analytics` |
| `LOG_LEVEL` | `warn` | cpe-sim's log level |

## Running an agent in it

Whatever is given after the image name runs once the gateway is up, so an
agent is added by building it into an image on top. With
[reflex](https://github.com/ispx-limited/reflex), which reads `wl` on a
Broadcom gateway:

```dockerfile
FROM ghcr.io/ispx-limited/reflex:<version> AS reflex
FROM chipset-harness
COPY --from=reflex /usr/bin/reflex /usr/bin/reflex
CMD ["/usr/bin/reflex"]
```

```bash
docker build -t gateway-with-agent .
docker run -d --cap-add NET_ADMIN \
  -e REFLEX_COLLECTOR_URL=http://your-collector:8080/ \
  gateway-with-agent
```

The tools are in `/usr/sbin`, where an agent that runs commands with an
empty environment still finds them.

## What each command answers

Anything not listed here exits non-zero with an error, as a tool does for
a command its driver does not have.

Broadcom, where `<radio>` is `wl0` or `wl1` and `<network>` is a radio's
name or a further network of it, such as `wl1.1`:

| Command | Answers |
| --- | --- |
| `wl -i <radio> chanim_stats` | The channel's airtime: the radio's own sending, its own networks, other networks, interference |
| `wl -i <radio> bs_data` | Each client's rate and share of the air since the last time it was asked |
| `wl -i <radio> counters` | The driver's frame, byte, retry and error counters |
| `wl -i <radio> dfs_status_all` | Radar detection state |
| `wl -i <radio> chan_info` | The channels the radio may use, and which need radar detection |
| `wl -i <radio> phy_tempsense`, `txchain`, `rxchain` | Temperature and antenna chains |
| `wl -i <network> sta_info all` | One block per client: signal per antenna, rates, counters, capabilities |
| `wl -i <network> ssid`, `bss`, `wpa_auth`, `map` | The network's name, state, security and EasyMesh role |
| `acs_cli2 -i <radio> -R` | The channel daemon's history of channel changes |
| `acs_cli2 -i <radio> dump scanresults` | The neighbours the daemon last heard |
| `acs_cli2 -i <radio> dump chanim` | Airtime on every channel of the band |

Qualcomm, where `<network>` is `phy0-ap0` and so on and `<phy>` is `phy0`
or `phy1`:

| Command | Answers |
| --- | --- |
| `iw dev` | Every interface, by radio |
| `iw dev <network> info` | The network's name, channel, width and transmit power |
| `iw dev <network> survey dump` | Every channel of the band. The one in use has active, busy, receive and transmit time since the radio started. The others have what the last scan measured, with no receive or transmit time, as ath11k reports them |
| `iw dev <network> station dump` | One block per client: signal per chain, rates with MCS and streams, counters, and the time spent sending to it and receiving from it |
| `iw dev <network> scan dump` | The neighbours the last scan heard |
| `iw phy <phy> channels` | The band's channels, with radar detection and DFS state |
| `iw phy <phy> info` | The radio's antennas |
| `hostapd_cli -i <network> get_config` | The network's security and its EasyMesh role, which `iw` does not know |

`/var/log/messages` gains hostapd's line each time a client leaves, in
the format of the family's firmware.

## How it stays consistent

The tools hold no state of their own about the home. `cpe-sim` runs the
profile with no ACS, and each command reads the gateway's `Device.WiFi.`
tree over the [local control API](local-control.md) and prints it in the
tool's format. So the Wi-Fi an ACS would read from the same profile and
the Wi-Fi an agent reads here are one home.

A tree holds what is true now, and a driver reports sums over time. The
harness keeps those sums: every read adds the time that has passed to
each counter at the shares the tree gives now. That is why `iw`'s busy
time never exceeds its active time, why receive and transmit time never
exceed busy time, and why no counter goes backwards between two reads.

What the tree does not hold is made the same way on every read, from the
gateway's serial number and the client's address: which antenna hears a
client best, a neighbour's address and signal.

A rate is never read from the tree. It is worked out from the client's
MCS, streams and width by the 802.11 formula, so a rate line always
agrees with itself.

## Limitations

- **The Qualcomm output is modelled, not captured.** Its layout is exact
  for `iw` 6.9, and the lines that appear are the ones ath11k and
  mac80211 fill. What firmware does behind a field is not modelled: a
  real radio may leave a counter at zero or update it every few seconds.
  A capture from a gateway would settle those, and none has been taken.
- **Qualcomm means ath11k under OpenWrt.** A gateway on Qualcomm's own
  driver has different tools (`wlanconfig`, `apstats`) and different
  text, which this does not print.
- **`iw phy <phy> info` is cut down** to the radio's name, index and
  antennas. The real command prints every band's capabilities as well.
- **`iw dev <network> scan dump` prints three elements** of each
  neighbour's beacon: its name, its channel and its load.
- **Interface counters do not follow the Wi-Fi.** The interfaces are real
  kernel interfaces with nothing on them, so `/proc/net/dev` shows almost
  no traffic while `wl` and `iw` report megabytes.
- **Nothing under `/sys/class/ieee80211`.** The interfaces are not radios
  to the kernel, so an agent that finds radios there, or reads a radio's
  temperature from `hwmon`, finds none.
- **No scan is started.** The dumps print what the profile's last scan
  holds. `iw dev <network> scan trigger` fails.
- **Reads only.** No command changes the home. To change it, use the
  local control API inside the container.
- **A wrong command's error text is not the tool's own.** The exit code
  is non-zero, and the message says what was wrong.
- **One gateway a container.**
