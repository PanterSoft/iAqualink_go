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
| WebSocket base | `wss://prod-socket.zodiac-io.com/devices` | Real-time streaming |
| AWS IoT | `a1zi08qpbrtjyq-ats.iot.us-east-1.amazonaws.com` | MQTT (undocumented) |

---

## References

- [tekkamanendless/iaqualink](https://github.com/tekkamanendless/iaqualink) — Go implementation for robot cleaners, primary source of the hex command protocol documentation
- [flz/iaqualink-py](https://github.com/flz/iaqualink-py) — Python async library, good reference for pool/spa controller commands
- [Home Assistant iaqualink integration](https://github.com/home-assistant/core/tree/dev/homeassistant/components/iaqualink) — uses iaqualink-py
- [openHAB community thread](https://community.openhab.org/t/new-binding-for-iaqualink-internet-connected-pools-jandy-zodiac/78677) — additional protocol observations
- [mitmproxy docs](https://docs.mitmproxy.org/) — traffic capture tool
