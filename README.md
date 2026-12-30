# iAqualink_go

Go client for Zodiac pool **heat pumps** (`zs500` / Z550iQ) on the iAqualink
cloud API. Unofficial, reverse engineered from the mobile app. No dependencies.

```
go get github.com/PanterSoft/iAqualink_go
```

## Supported devices

| `DeviceType` | Product | Status |
|---|---|---|
| `zs500` | Zodiac ZS500 / Z550iQ pool heat pump | Supported — full control via `heatpump` |
| anything else | all other iAqualink equipment (pumps, chlorinators, robots …) | Listed by `ListDevices`, but `heatpump.New` rejects it with `ErrUnsupportedDevice` |

## Library

```go
c, err := iaqualink.NewClient(ctx, email, password)
devices, err := c.ListDevices(ctx)

h, err := heatpump.New(devices[0], c.Session())   // zs500 only
st, err := h.GetState(ctx)                        // st.WaterTemp, st.Mode, st.Activity, …

h.SetTargetTemperature(ctx, 28.5)
h.SetMode(ctx, heatpump.ModeBoost)                // Boost | Eco | Smart
h.SetPower(ctx, false)
```

The OAuth token expires after ~1 hour; `Session` refreshes itself on every token
read, so a `*Session` can be held for the lifetime of the program. Persist it
with `json.Marshal` and restore with `SessionFromJSON` to skip re-entering the
password.

`ListDevices` returns everything on the account; anything whose `DeviceType` is
not `zs500` is not handled here and `heatpump.New` rejects it with
`ErrUnsupportedDevice`.

### Limits worth knowing

- **No power measurement.** The shadow exposes no watts — `CompressorSpeed` and
  `FanRPM` are the only load proxies. Consumption per stage is meant to be
  supplied by the user (or read from a separate meter) at the evcc layer.
- **No push.** zs500 does not stream over the Zodiac WebSocket; poll `GetState`.
  The API rate-limits below roughly one request per 10 s.
- **Compressor protection.** Powering off coasts the compressor down over ~70 s.
  Do not switch a running unit off and straight back on.
- The setpoint has a 2 °C hysteresis window, so a small write may change nothing
  observable. Confirm by reading `TargetTemp` back, not by watching `Activity`.

## CLI

```
go build ./cmd/iaqualinkctl

cp .env.example .env          # IAQUALINK_EMAIL / IAQUALINK_PASSWORD
iaqualinkctl login            # session cached in ~/.config/iaqualink/session.json
iaqualinkctl devices
iaqualinkctl status  <serial>
iaqualinkctl set-temp <serial> 28.5
iaqualinkctl mode    <serial> eco|smart|boost
iaqualinkctl cooling <serial> on|off
iaqualinkctl on|off  <serial>
```

Instead of `.env`, the login can come from Bitwarden through
[fnox](https://fnox.jdx.dev) (`fnox.toml`, vault item `iaqualink`):

```sh
export BITWARDENCLI_APPDATA_DIR="$HOME/Library/Application Support/Bitwarden CLI personal" # macOS
export BW_SESSION="$(bw unlock --raw)" # first time on a device: bw login
fnox exec -- iaqualinkctl login
```

Reverse-engineering aids: `shadow` (raw JSON), `diff <serial> [seconds]` (poll
and print only what changed), `features`.

## Contributing

Parts of the protocol are still guesses. See
[REVERSE_ENGINEERING.md](REVERSE_ENGINEERING.md) for what is known, how it was
established, and the capture workflow. `ErrUnknownResponse` means the API
returned something this library does not model — capture it and open an issue.

Most wanted: a power or current field anywhere in the `hp_0` block. `diff` is
the tool for finding it.

## Disclaimer

Not affiliated with or endorsed by Zodiac / Fluidra. Use at your own risk;
writing bad values to pool equipment can damage it.

## License

[MIT](LICENSE)
