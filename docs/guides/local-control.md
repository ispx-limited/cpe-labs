# Local Control

An ACS sees a device only through the management protocol. Some of what a real device does never crosses it: a subscriber changes the WiFi name in the device's own GUI, a firewall in front of the device starts dropping connection requests. To test how an ACS copes, something other than the ACS has to make those things happen. The local control API is that something.

It is an HTTP listener, off by default:

```bash
bin/cpe-sim \
  --profile=profile.yaml \
  --acs-url=http://acs.example.com:7547/cwmp \
  --cr-bind-addr=0.0.0.0:7547 \
  --cr-publish-path=Device.ManagementServer.ConnectionRequestURL \
  --control-addr=127.0.0.1:9100
```

The API has no authentication and can change any device in the fleet. Bind it to loopback or to a lab network, never to an address the ACS under test or anything untrusted can reach. It serves for as long as the process runs, so it is useful only in daemon mode: with a connection-request listener or a periodic inform schedule keeping the simulator alive.

A device is named by its simulator id or by its serial number, whichever the test has to hand. `GET /cpes` lists both:

```bash
curl -s http://127.0.0.1:9100/cpes
# {"cpes":[{"id":"cpe-0","serial":"SIM-0001"}]}
```

## Reading what the device holds

```bash
curl -s 'http://127.0.0.1:9100/cpes/SIM-0001/parameters?path=Device.WiFi.SSID.1.SSID'
# {"parameters":{"Device.WiFi.SSID.1.SSID":"home"}}
```

`path` may be given more than once. A path that ends in a dot reads the whole subtree, as a partial path does in `GetParameterValues`.

This is the device's own state, which is the point: it is how a test checks that a write the ACS reports as applied really landed, or that a value the ACS still shows is no longer the device's.

## Changing a value at the device

```bash
curl -s -X PATCH http://127.0.0.1:9100/cpes/SIM-0001/parameters \
  -d '{"parameters":{"Device.WiFi.SSID.1.SSID":"changed-in-the-gui"}}'
```

The change is the device's own, the kind a subscriber makes in its GUI. It does not pass through the ACS and is not limited to leaves the ACS may write.

It honors the notification attributes the ACS has set, exactly as a change inside real firmware does. A parameter with active notification opens a session with `4 VALUE CHANGE`; one with passive notification rides the next Inform; one with neither is invisible to the ACS until the ACS reads it. That last case is the one worth testing: the ACS's stored copy and the device now disagree, and nothing has told the ACS.

Every value is checked against its leaf's type before any is written. One bad value writes nothing.

## Making the device unreachable

```bash
curl -s -X PUT http://127.0.0.1:9100/cpes/SIM-0001/connection-request -d '{"mode":"silent"}'
```

| Mode | What the ACS sees |
| --- | --- |
| `answer` | The default: the request is authenticated, throttled and answered. |
| `silent` | The connection opens and nothing comes back, so the ACS waits out its own timeout. This is a filtered port. |
| `refuse` | The connection is closed with no response. |

The device is not told about a request it did not answer, so it opens no session. It still informs on its own schedule, which is how a real device behind such a fault is eventually reached. The mode stays until it is changed again.

## Opening a session now

```bash
curl -s -X POST http://127.0.0.1:9100/cpes/SIM-0001/inform
```

Runs a session with a `2 PERIODIC` Inform and returns when it ends: 204 when the session completed, 502 with the error when it did not. A test that has made a device unreachable uses this in place of waiting for the periodic interval.

## Knowing a woken session has ended

```bash
curl -s http://127.0.0.1:9100/cpes/SIM-0001
# {"id":"cpe-0","serial":"SIM-0001","connection_requests":{"accepted":4,"answered":4}}
```

An ACS knows a connection request was accepted the moment the device answers it. Nothing tells it when the session that request started has ended, and a test that wakes a device and then looks at what the session did would otherwise have to guess. `accepted` counts the connection requests the device has taken, over HTTP or UDP, and is incremented before the device answers. `answered` is how many of them a completed session has since announced. The two are equal exactly when no accepted request is still waiting for its session to finish, so a test waits for that.

## Responses

A change answers `204 No Content`. A read answers `200` with JSON. An error answers a JSON body with one `error` field: `404` for a device or path that does not exist, `400` for a value or body that does not parse, and `409` when the device has no connection-request listener or does not speak CWMP.
