# iAqualink_go

Go client for the iAqualink / Zodiac cloud APIs — monitor and control pool heat
pumps and robot cleaners. Unofficial, reverse engineered from the mobile app.

```
go get github.com/PanterSoft/iAqualink_go
```

## Library

```go
c, err := iaqualink.NewClient(ctx, email, password)
devices, err := c.ListDevices(ctx)

h, err := heatpump.New(devices[0], c.Session())   // zs500
st, err := h.GetState(ctx)                        // st.WaterTemp, st.Mode, …
h.SetTargetTemperature(ctx, 28.5)

r, err := robot.Open(devices[1], c.Session())     // i2d_robot / cyclonext
r.Start(ctx)
```

The OAuth token expires after ~1 hour; `Session` refreshes itself on every token
read, so a `*Session` can be held for the lifetime of the program. Persist it
with `json.Marshal` and restore with `SessionFromJSON` to skip re-entering the
password.

## Supported devices

| DeviceType  | Hardware                        | Package    | Status                        |
|-------------|---------------------------------|------------|-------------------------------|
| `zs500`     | Zodiac Z550iQ / ZS500 heat pump | `heatpump` | power, mode, setpoint, cooling |
| `cyclonext` | Zodiac Voyager robot            | `robot`    | state, start/stop, WS stream  |
| `i2d_robot` | Polaris IQ robot                | `robot`    | status, start/stop, lift, move |
| `aqd`       | Jandy AquaLink controller       | `pool`     | raw commands only             |
| `exo`       | Chlorinator                     | —          | not implemented               |

## CLI

```
go build ./cmd/iaqualinkctl

cp .env.example .env          # IAQUALINK_EMAIL / IAQUALINK_PASSWORD
iaqualinkctl login            # session cached in ~/.config/iaqualink/session.json
iaqualinkctl devices
iaqualinkctl status  <serial>
iaqualinkctl set-temp <serial> 28.5
iaqualinkctl mode    <serial> eco|smart|boost
iaqualinkctl on|off  <serial>
iaqualinkctl start|stop <serial>
```

Reverse-engineering aids: `shadow` (raw JSON), `diff <serial> [seconds]` (poll
and print only what changed), `features`, `watch` (WebSocket stream), `raw
<serial> <command> [params]`.

`cmd/capture` pretty-prints a mitmproxy HAR/dump of app traffic with decoded
payloads and redacted credentials.

## Contributing

Large parts of the protocol are still guesses. See
[REVERSE_ENGINEERING.md](REVERSE_ENGINEERING.md) for what is known, how it was
established, and the capture workflow. `ErrUnknownResponse` means the API
returned something this library does not model — capture it and open an issue.

## Disclaimer

Not affiliated with or endorsed by Zodiac / Fluidra. Use at your own risk;
writing bad values to pool equipment can damage it.
