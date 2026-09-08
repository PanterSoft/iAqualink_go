# iAqualink Protocol — Reverse Engineering Plan

## Current Knowledge

The iAqualink ecosystem has **three distinct API layers**, each covering different device families and capabilities.

### Layer 1 — iAqualink Legacy REST API (`r-api.iaqualink.net`)

**Status: mostly documented**

Used by older pool/spa controllers and i2d_robot devices (Polaris IQ series).
Authentication is via `authentication_token` + `user_id` query parameters.

| Endpoint | Status | Notes |
|---|---|---|
| `POST /users/v1/login` → Zodiac | Done | Shared with Zodiac API |
| `GET /devices.json` | Done | Lists all registered devices |
| `POST /devices/{sn}/execute_read_command.json` | Done | i2d_robot hex command bus |

The `execute_read_command` endpoint tunnels a binary command protocol over hex-encoded query strings.
The codec is implemented in `internal/hexcmd/`. Known commands and response formats are documented there.

**Gaps:**
- Not all hex command opcodes are known (see hexcmd/codec.go for placeholders)
- Pool/spa controller (`aqd` device type) REST commands are undocumented

---

### Layer 2 — Zodiac REST API (`prod.zodiac-io.com`)

**Status: mostly documented**

Used by robot cleaners (cyclonext, exo) and newer devices.
Authentication uses the `IdToken` JWT from the Cognito OAuth flow.

| Endpoint | Status | Notes |
|---|---|---|
| `POST /users/v1/login` | Done | Main authentication endpoint |
| `POST /users/v1/refresh` | Done | Token refresh |
| `GET /devices/v2/{sn}/shadow` | Done | Get current device state |
| `POST /devices/v1/{sn}/shadow` | Done | Update desired state |
| `GET /devices/v2/{sn}/features` | Done | List supported features |
| `GET /devices/v2/{sn}/site` | Done | Timezone info |
| `POST /devices/v1/{sn}/ota` | Done | Check firmware updates |
| `GET /devices/v2/{sn}/info` | **Unknown** | TODO |

**Gaps:**
- `GET /devices/v2/{sn}/info` response schema is unknown
- `POST /push/v1/users/unregister-mobile` purpose unknown
- `POST /v2/signout` on `prm.iaqualink.net` purpose unknown
- The shadow state schema for `exo` chlorinators needs more samples

---

### Layer 2b — Zodiac heat pumps (`zs500`)

**Status: read + setpoint write confirmed against hardware (Z550iQ-MD4, fw 13.7.0)**

The `zs500` family (Z550iQ / ZS500 pool heat pumps) is served by the Zodiac API
but **not** on the same routes as the robots. Probed with a valid `IdToken`:

| Endpoint | Result |
|---|---|
| `GET /devices/v1/{sn}/shadow` | **200 — the only way to read state** |
| `POST /devices/v1/{sn}/shadow` | **200 — accepts `desired`, echoes it back** |
| `GET /devices/v2/{sn}/shadow` | 400 `request is invalid; missing signature` |
| `GET /devices/v2/{sn}/info` | 400 `missing signature` |
| `GET /devices/v2/{sn}/features` | 500 `Cannot read properties of null` |
| `GET /devices/v2/{sn}/site` | 200 `{"time_zone":"+02:00","daylight_savings":1}` |
| `GET /devices/v1/{sn}/{info,features,ota,schedule,settings}` | 403 — route does not exist |

Note the version inversion versus cyclonext: **shadow is v1, site is v2.** The
403s are API Gateway rejecting unrouted paths, not authorization failures.

The WebSocket (`wss://prod-socket.zodiac-io.com/devices`) accepts the
connection and the `subscribe` frame but never sends anything back for this
device, with `userId` as either a string or a number. **Poll the shadow
instead.**

#### Equipment block `hp_0`

Temperatures are **tenths of a degree Celsius** (`300` = 30.0 °C).

| Field | Meaning | Confidence |
|---|---|---|
| `sn` | heat pump's own serial (≠ the connectivity module's) | confirmed |
| `et` / `md` / `hs` | `HEAT_PUMP` / `MD4` / `4 kW` | confirmed |
| `vr`, `cmpVr`, `fanVr` | firmware versions | confirmed |
| `tsp` | target setpoint, tenths °C | confirmed (writable) |
| `sns_1` / `sns_2` | `{type: water\|air, state, value}` — match on `type`, not slot | confirmed |
| `fan` | fan speed, rpm | confirmed |
| `cmprSpd` | compressor speed; 0 = idle | confirmed |
| `errorCode` | `"0"` when healthy — a *string*, not empty | confirmed |
| `led` | 0/1 panel LED | confirmed |
| `state` | power: `1` on, `0` off | confirmed |
| `st` | mode: `0` Boost, `1` Eco, `2` Smart | confirmed |
| `cl` | cooling **permitted**: `1` may cool, `0` heat only | confirmed |
| `status` | `0` off, `1` idle, `2` active (fan/compressor running) | confirmed |
| `hp` | heating priority per the device owner; could not be exercised | **unconfirmed** |
| `reason` | `6` active, `3` ramping down, `8` stopped/idle, `0` transient | partly confirmed |
| `debug` | reboot count, mqtt disconnects, per-task stack usage | confirmed |

Writes take the same envelope as the robots:

```json
POST /devices/v1/{sn}/shadow
{"state":{"desired":{"equipment":{"hp_0":{"tsp":285}}}}}
```

The response echoes `desired` plus a server-generated `clientToken`
(`REQ-lBvgm6pO`). `desired` is consumed by the device and reads back as `null`
on the next GET, so confirm a write by polling `reported`.

#### How the mapping was established

No mitmproxy needed. `iaqualinkctl diff <serial>` polls the shadow and prints
only changed fields; the owner drove the unit from the iAqualink app while it
recorded, and each action showed up as an isolated diff:

Beware of rate limiting while attributing diffs: two consecutive 429s opened a
70-second blind window that merged the "power on" and "Eco" actions into a
single diff cluster, which initially produced the wrong conclusion that
powering on resets the mode to Eco. A later API power-cycle disproved it — the
mode is preserved. Poll no faster than 10 s and leave a clear gap between
actions.

| App action | Shadow change |
|---|---|
| power off | `state 1→0`, `status 2→0` (compressor coasted to 0 over ~70 s) |
| power on | `state 0→1`, `status 0→1` |
| Eco | `st 0→1` |
| Cooling allowed on, then off | `cl 0→1`, then `cl 1→0` |
| Smart | `st 1→2` |
| Boost | `st 2→0`, compressor ramps to 100 |

Note the API rate-limits at roughly **one request per 10 s** (HTTP 429 at 4 s).

#### Confirmed writes

The desired-side field names match the reported-side names. Each of these was
written through `POST /devices/v1/{sn}/shadow` and observed landing in
`reported` within ~14 s, then restored:

| Field | Written | Result |
|---|---|---|
| `tsp` | 300 → 290 → 300 | setpoint tracked the write |
| `st` | 0 → 2 → 0 | mode boost → smart → boost |
| `cl` | 0 → 1 → 0 | cooling permitted, then heat-only again |
| `st` | 0 → 1 → 0 | mode boost → eco → boost |
| `state` | 1 → 0 → 1 | power off, held ~3 min, on again |

#### Deadband

Per the device owner, the unit applies a **2 °C hysteresis window** around the
setpoint so it does not short-cycle. This matters for anyone driving it: a
setpoint write inside that window produces **no state change at all**, and a
unit that has just stopped will not restart until the water drifts past the
window. Do not treat "wrote `tsp`, nothing happened" as a failed write —
confirm the write by reading back `tsp`, not by watching the compressor.

#### Cooling — flag confirmed, cycle NOT observed

Setting `cl=1` with `tsp` (27.0 °C) below water (28.9 °C) made the unit **stop
heating**, it did not start cooling:

```
cmprSpd 100 → 72 → 50 → 29 → 0     status 2 → 1     reason 6 → 3 → 8
```

Lowering `tsp` further to 25.5 °C did not start a compressor either, within a
~70 s window. That window is too short to conclude anything: the compressor had
just spun down and heat pumps typically enforce a multi-minute anti-restart
delay. **Whether `cl=1` actually produces a cooling cycle on this unit is still
unverified** — all that is confirmed is that the flag reads and writes.

`cl` is a permission, not a mode selector. The unit always drives toward
`tsp`; with `cl=1` it may run the compressor in reverse to cool when the water
is *above* `tsp`, and with `cl=0` it only heats and idles once warm enough.
Both toggles above were made with `tsp` above the water temperature, so no
cooling cycle actually started — only the flag was observed.

Power-off timing: `state` and `status` flip immediately, but the compressor
coasts down over ~90 s (100 → 93 → 72 → 0) with the fan stopping last. On
power-up the unit reports `status 1` (idle) for ~60 s before the fan restarts
and it returns to `status 2`. **The mode is preserved across a power cycle.**

**Open gaps:**
- `hp` (heating priority) — not operable on the reference unit.
- Setpoint limits — this library rejects outside 5–40 °C, which is a guess.
- Scheduling (no route found on this account).
- Whether a shadow write can start the unit as a side effect. Observed once:
  after writing the already-current `tsp`, the unit moved idle → fan → compressor
  within a few minutes. Setpoint (30.0) was above water temp (29.5), so a heating
  demand already existed and causation is **not** established.

---

### Layer 3 — Zodiac WebSocket API (`prod-socket.zodiac-io.com`)

**Status: partially documented**

Used for real-time streaming of device state changes.

| Action | Status | Notes |
|---|---|---|
| `subscribe` | Done | Get current state + streaming updates |
| `setState` | Done | Push desired state |

**Gaps:**
- Only tested with `cyclonext` devices
- Unknown whether `i2d_robot` devices support WebSocket
- The `metadata` object structure (timestamps) is understood but not exposed in the library yet

---

### Layer 4 — AWS IoT MQTT (`a1zi08qpbrtjyq-ats.iot.us-east-1.amazonaws.com`)

**Status: not reverse-engineered**

The mobile app appears to use this endpoint for some communication, signed with AWS Signature v4.
The binary protocol (likely MQTT over WebSocket) has not been decoded.

**What we know:**
- The login response includes temporary AWS credentials (`credentials.AccessKeyId`, `SecretKey`, `SessionToken`)
- The URL uses AWS4-HMAC-SHA256 signed query parameters
- The `IdentityId` field in credentials may be the Cognito identity pool ID

**Priority:** Low — the Zodiac WebSocket API appears to cover the same functionality.

---

## Reverse Engineering Methodology

### Tools

1. **mitmproxy** — HTTPS man-in-the-middle proxy for capturing app traffic
2. **`cmd/capture`** — this repo's tool for parsing and decoding captured traffic
3. **Wireshark** — for MQTT/binary protocol analysis (Layer 4)
4. **Frida** — for bypassing certificate pinning if the app enables it

### Standard Capture Workflow

Follow this workflow to document a new API endpoint or command:

1. Install mitmproxy: `brew install mitmproxy`
2. Start the proxy: `mitmproxy --listen-port 8080`
3. On your phone, set the WiFi proxy to `<your-mac-ip>:8080`
4. Install the mitmproxy CA certificate on your phone (follow mitmproxy docs)
5. **Log out of the iAqualink app first** to ensure you capture the login flow
6. Open the app, log in, and perform **one specific action**
7. Stop the proxy: save the capture (`w` in mitmproxy, or use `mitmdump`)
8. Remove the proxy settings from your phone immediately
9. **Change your iAqualink password** if you captured real credentials
10. Decode the capture: `mitmdump -r capture.mitm -n | iaqualink-capture`

### Targeted Actions to Capture

Prioritize these unknown areas:

- [ ] **`zs500` — confirm `state`/`st`/`cl` are writable, not just readable**
- [ ] `GET /devices/v2/{sn}/info` — open the device info screen in the app
- [ ] Pool/spa controller (`aqd` device type) — any control operation
- [ ] `exo` chlorinator shadow state — set the production level
- [ ] AWS IoT MQTT connection setup — use Wireshark with `ssl.keylog_file`
- [ ] Schedule setting for i2d_robot — set a new schedule in the app
- [ ] Error recovery flow — trigger and clear a robot error

### Adding New Commands (i2d_robot)

1. Capture the traffic for the command using mitmproxy
2. Note the `request` parameter value (e.g. `0A1240`)
3. Note the `response` hex string
4. Add a constant in `internal/hexcmd/codec.go`
5. If the response has a new structure, add a `Decode*` function
6. Add a high-level method in `robot/robot.go`
7. Add a test in `internal/hexcmd/codec_test.go` with the captured hex sample

### Adding New Shadow State Fields (cyclonext / exo)

1. Capture `GET /devices/v2/{sn}/shadow` before and after each UI action
2. Diff the `state.reported.equipment` objects
3. Document the field name, value range, and meaning in `robot/robot.go`
4. Add typed accessors to the relevant device struct

### Certificate Pinning

If the app starts rejecting mitmproxy's certificate, it may have enabled SSL
pinning. Options:

- Use an older version of the app (downgrade via APK or IPA)
- Use Frida to hook the `TrustManager` / `SSLPinningMode` at runtime
- Use an Android emulator with Magisk + MagiskTrustUserCerts

---

## Known API Constants

These values appear to be hardcoded in the mobile app and are required for all API calls:

| Constant | Value | Used in |
|---|---|---|
| API key | `EOOEMOW4YR6QNB07` | All legacy iAqualink + Zodiac login calls |
| iAqualink base | `https://r-api.iaqualink.net` | Legacy REST API |
| Zodiac base | `https://prod.zodiac-io.com` | Zodiac REST API |
| WebSocket base | `wss://prod-socket.zodiac-io.com/devices` | Real-time streaming (not used by `zs500`) |
| AWS IoT | `a1zi08qpbrtjyq-ats.iot.us-east-1.amazonaws.com` | MQTT (undocumented) |

---

## References

- [tekkamanendless/iaqualink](https://github.com/tekkamanendless/iaqualink) — Go implementation for robot cleaners, primary source of the hex command protocol documentation
- [flz/iaqualink-py](https://github.com/flz/iaqualink-py) — Python async library, good reference for pool/spa controller commands
- [Home Assistant iaqualink integration](https://github.com/home-assistant/core/tree/dev/homeassistant/components/iaqualink) — uses iaqualink-py
- [openHAB community thread](https://community.openhab.org/t/new-binding-for-iaqualink-internet-connected-pools-jandy-zodiac/78677) — additional protocol observations
- [mitmproxy docs](https://docs.mitmproxy.org/) — traffic capture tool
