# Vendor Profiles

A profile is a YAML (or JSON) file that describes the parameter tree a simulated CPE reports. Operators write one profile per device shape; `bin/cpe-sim --profile=path.yaml` loads it at startup.

## Schema (v0)

```yaml
parameters:
  # Concrete leaves
  - path: Device.DeviceInfo.Manufacturer
    value: "ACME Corp"
  - path: Device.DeviceInfo.UpTime
    type: xsd:unsignedInt
    value: "3600"

  # Variable-arity tables: {i} materializes N instances at load time
  - path: Device.WiFi.AccessPoint.{i}.SSID
    type: xsd:string
    instances: 2
    value: "guest-{i}"
    writable: true
```

### Row fields

| Key         | Required               | Default       | Notes                                                  |
|-------------|------------------------|---------------|--------------------------------------------------------|
| `path`      | yes                    | -             | Dot-separated parameter path. May contain `{i}` exactly once as a complete segment, OR pre-numbered concrete instances (`...AccessPoint.1.SSID`), OR neither. |
| `type`      | no                     | `xsd:string`  | One of: `xsd:string`, `xsd:int`, `xsd:unsignedInt`, `xsd:unsignedLong`, `xsd:boolean`, `xsd:dateTime`, `xsd:base64`, `xsd:hexBinary`. |
| `value`     | no                     | type-zero     | Canonical wire form. `{i}` literals in the value substitute the instance number when materializing a `{i}` row. |
| `writable`  | no                     | `false`       | Read-only by default. Operators opt parameters into writability explicitly. |
| `instances` | yes if `path` has `{i}` | -             | Positive integer. Required on `{i}` rows; rejected on non-`{i}` rows. All `{i}` rows under the same table parent must agree on `instances`. |

### Defaults

When a key is omitted:

- **`type`** -> `xsd:string` (the most common case)
- **`writable`** -> `false` (read-only; opt-in to writability)
- **`value`** -> empty string for `xsd:string` / `xsd:base64` / `xsd:hexBinary`, `"0"` for `xsd:int` / `xsd:unsignedInt` / `xsd:unsignedLong`, `"false"` for `xsd:boolean`, `"1970-01-01T00:00:00Z"` for `xsd:dateTime`

### Strict decode

Unknown keys at any level reject the profile at load time. Catches typos before they become silent runtime bugs.

### JSON

The same schema works as JSON (`gopkg.in/yaml.v3` accepts JSON natively). Use whichever is easier to author.

## Examples

- `example-tr181-minimal.yaml`: modern TR-181 (`Device.*`) shape with DeviceInfo, ManagementServer, and a WiFi AccessPoint table
- `example-tr098-genieacs-sim.yaml`: TR-098 (`InternetGatewayDevice.*`) layout matching the structure of [genieacs-sim](https://github.com/zaidka/genieacs-sim)'s reference data model
- `example-arris/`: TR-098 residential gateway as a multi-file directory profile, with WAN and WiFi counters, associated-device tables and vendor extensions
- `example-sagemcom-fast5598/`: TR-181 residential gateway, same shape in the modern data model
- `example-sagemcom-fast5280/`: TR-181 residential gateway reporting the firmware build named in this router's public vulnerability record, for exercising an ACS's compliance and inventory handling against a real match
- `example-arris-nvg599/`: TR-098 residential gateway reporting the firmware build named in the 2017 SharknAT&To research, which never received a CVE. The counterpart to the 5280: one exercises matching against public CVE feeds, the other against a notice an operator has to record themselves
- `example-sagemcom-fast5599/`: TR-181 WiFi 7 fibre gateway with five switch ports, a 10 Gbit/s uplink enumerated last in `Device.Ethernet.Interface.`, an SFP cage that also reports `Upstream=true` while dormant, three radios including 6 GHz across nine access points, local accounts under `Device.UserAccounts.User.` rather than `Device.Users.User.`, and a mesh kept under `Device.WiFi.MultiAP.X_SAGEMCOM_MultiAPConfig` with no APDevice or Data Elements table. Converted from a real unit's data model dump, so the tree is the device's rather than an idealised one
- `example-asus-rt-ax88u/`: TR-181 consumer router whose mesh (AiMesh), site survey and remote-management controls live under X_ASUS_ subtrees rather than the standard objects, with the WAN enumerated last in Device.Ethernet.Interface. and a firmware build named in the router's public vulnerability records, written the way the router writes it (an underscore before the build number) where the public feed writes a dot. The profile for testing that an ACS surveys a vendor instead of assuming the baseline, and compares version forms correctly
- `example-zyxel-ex3301/`: TR-181 Wi-Fi 6 Ethernet IAD (the AX1800 gateway on UK standard packages) with one GbE WAN and four GbE LAN ports, two FXS lines behind a SIP client, two 2x2 radios whose association tables carry every per-client measurement the standard defines (signal, noise, SNR, rates, retries, bytes, association time), and an EasyMesh controller with two WX3100-T0 extenders, one on a 5 GHz wireless backhaul and one wired, described in both `Device.WiFi.MultiAP` and TR-181 2.21 `Device.WiFi.DataElements` (RCPI signal, operating class profiles, backhaul stats, the controller's channel scans). The firmware carries a TR-369 agent as well as the CWMP client, so this is the profile to run dual-stack. Modelled from the published datasheets and the data model, not from a capture; the OUI is the documentation OUI
- `example-zyxel-wx3100/`: TR-181 Wi-Fi 6 mesh extender, the EasyMesh agent of the EX3301 profile above, as a managed device of its own: no WAN, a bridge interface with the address its gateway leased it, `Device.GatewayInfo` naming that gateway the way TR-069 Annex F has a LAN device do, two fronthaul radios with their clients, and the backhaul as a `Device.WiFi.EndPoint` station on the 5 GHz radio with the link's signal and rates from this end. Pairs with the gateway profile by construction: the same `--seed` and instance index produce the same serial, bridge MAC, backhaul radio and clients the gateway's mesh trees list for its landing extender, so an ACS sees the two as one home. CWMP only, as the model is
- `example-wifi-analytics/`: TR-181 Wi-Fi 6 gateway that reports everything a WiFi analytics collector reads, standard where TR-181 has the value (radio and client statistics, the Data Elements airtime split and channel scan, the neighbouring Wi-Fi diagnostic, temperature sensors, the IP ping diagnostic) and under `X_00005E_` where it does not (a client's MCS, streams, drops, queue and disconnects, a radio's channel history, the bridge table). Its gauges use `pull` and `daily`, so a collector's charts show evenings rather than noise. A 2.4 GHz and a 5 GHz radio with eight clients and an extender on a backhaul network. Not a model of any real device; the OUI is the documentation OUI
- `example-zyxel-ex5601/`: TR-181 Wi-Fi 6 fibre gateway with an Ethernet WAN, the shape that recurs across more operators than any other. Modelled from public operator catalogues, not from a capture; the OUI is the documentation OUI
- `example-avm-fritzbox-7690/`: TR-181 Wi-Fi 7 gateway and the only tri-band model here, with a 6 GHz radio beside 2.4 and 5. The counterexample for anything that assumes two radios a device. Modelled from public operator catalogues; the OUI is the documentation OUI
- `example-calix-gigaspire-u6/`: TR-181 carrier-managed Wi-Fi 6 system, with WiFi, hosts and interfaces, so a TR-369 agent run from it has a real data model to provision and not only an identity. It keeps `Device.ManagementServer`, so the same profile runs as a CWMP or a USP cohort
- `example-nokia-g2426ga/`: TR-181 integrated GPON gateway, with the optical termination inside the box. Modelled from public operator catalogues; the OUI is the documentation OUI
- `example-technicolor-cgm4331/`: TR-098 DOCSIS 3.1 cable gateway, which keeps the older data model in a mixed fleet beside the TR-181 devices. Modelled from public operator catalogues; the OUI is the documentation OUI
- `example-tplink-ex820v/`: TR-181 multi-gig gateway with voice, the profile that exposes `Device.Services.VoiceService` with line state, directory number and SIP registration. Modelled from public operator catalogues; the OUI is the documentation OUI
- `example-impaired-wifi/`: a deliberately unhealthy TR-098 home, with weak client signal on both radios, climbing Wi-Fi and WAN error counters, a pinned channel and transmit power at maximum. It shares `scale-tr098`'s identity, since sick homes are the same hardware as healthy ones: run a small cohort beside a healthy fleet, with a fleet offset so serials do not collide
- `scale-tr098/`: a generic TR-098 gateway sized for 150k to 200k CPE runs. Same parameter and generator class as the vendor examples, with a 300 second inform interval, a real firmware fetch, an 8-character serial tail and no address pools. See [Running a large fleet](../docs/guides/large-fleets.md).

## Out of scope (v0)

- Profile inheritance (`extends:`)
- Selector model (which profile applies to which simulated CPE)
- Vendor quirks (malformed XML emitters, non-standard fault codes)
- Nested tables (`{i}.{j}.{k}`), single-level only in v0
- Per-instance `{i}` substitution at runtime AddObject: cloned instances retain literal `{i}` until the ACS overwrites via SetParameterValues
