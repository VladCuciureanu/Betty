# Architecture

Betty is split into four layers. Each one depends only on the layers inside
it, so the rules about devices never depend on an operating system, and the
use cases never depend on how they are presented.

```
presentation ─┐
              ├──▶ application ──▶ domain
infrastructure┘
```

`internal/archtest` enforces these rules: `go test ./...` fails when a
package imports a layer it must not, or when the domain or application
imports anything outside the standard library, or the parts of it that reach
the operating system (`os`, `os/exec`, `syscall`, `net`, `unsafe`).

## Layers

| Layer | Package | Holds | May import |
| --- | --- | --- | --- |
| Domain | `internal/domain` | Devices, endpoints, properties and their typed values, capabilities, batteries, adapters, GATT and driver descriptions, errors, the standard GATT profiles Betty reads (Battery Level, Device Information), and the rules about them: resolving a device query, merging device lists, applying what drivers report, detecting device changes, validating property input, correlating batteries by address | The portable standard library only |
| Application | `internal/app` | The use cases, and the ports they need | Domain, the portable standard library |
| Infrastructure | `internal/infra/...` | Implementations of the ports on each platform | Application, domain, the driver SDK, other infrastructure |
| Presentation | `internal/presentation/...` | The command line, `bt serve`, and the JSON contract | Application, domain, other presentation |

`cmd/bt` is the composition root: it builds the infrastructure for the
platform, hands it to the application as ports, and hands the application to
the command line. It is the only package that sees every layer.

The public driver SDK in `driver/` and the drivers in `cmd/bt-driver-*`
sit outside the layers. Only `internal/infra/drivers` speaks the driver
protocol; the rest of Betty sees drivers through the application's `Drivers`
and `DriverRegistry` ports.

## Values

A property's value is a `domain.Value`: text, an integer, a number, a
boolean, a battery, or a structured value a driver defines. The domain and
application never see JSON. Each adapter spells values in its own format:
`presentation/jsonapi` for Betty's JSON API, `infra/drivers` for the driver
protocol. The two formats agree today, but neither depends on the other.

Each property also records its `domain.Source`: the operating system, a
standard GATT profile, or a named driver. When two sources report the same
property, a domain rule decides, not the order they ran in: a reading from
the device itself beats one from a correlated endpoint, and an exact reading
beats an estimate (`Property.Trust`). Between equals, a driver's later report
replaces an earlier one (`Property.Supersedes`, used by `ApplyEnrichments`),
while the system's battery never replaces one the device already has
(`AttachBatteries`).

## Application

`app.Service` offers every use case. Its own methods are the device use
cases, which all find a device the same way; three groups hold the rest:

- **Devices** (`Service`): `List`, `Scan`, `Inspect`, `Capabilities`,
  `DeviceKey`, `Pair`, `Unpair`, `Connect`, `Disconnect`, `GetProperty`,
  `GetPropertyAll`, `SetProperty`, and the watches `WatchProperty` and
  `WatchDevices`, which run until their context ends.
- **GATT** (`Service.GATT`): `Services`, `Characteristics`, `Descriptors`,
  `Read`, `ReadDescriptor`, `MTU`, `Write`, `WriteDescriptor`, `Watch`.
  It finds its device through the device use cases.
- **Drivers** (`Service.Drivers`): `List`, `Install`, `Upgrade`, `Remove`,
  `ExportState`, `ImportState`, `Check`.
- **Adapters** (`Service.Adapters`): `List`, `Set`.

It reaches the outside world only through ports (`app.Ports`):

| Port | Purpose | Implemented by |
| --- | --- | --- |
| `Radio` | The platform's own Bluetooth stack: list, scan, pair, connect. Its documentation states what the use cases rely on, such as a device vanishing from `List` | `infra/platform` (IOBluetooth, BlueZ, WinRT) |
| `AdapterControl` | Report and change the local adapter; optional | `infra/platform` (changes are unsupported on macOS) |
| `GATT` | BLE scanning and raw GATT: services, characteristics, descriptors, and reading a whole service at once. It knows no profiles; the domain decodes them | `infra/ble` (tinygo.org/x/bluetooth) |
| `BatterySource` | Batteries the OS reports by address; optional | `infra/battery` (HID, IOBluetooth, `system_profiler`) |
| `Drivers` | Ask drivers to inspect devices, and get, set or watch properties; optional | `infra/drivers` |
| `DriverRegistry` | Install, upgrade, remove and check drivers, and move their state; optional | `infra/drivers` |

Use cases report warnings and diagnostics to the `app.Reporter` that their
context carries (`app.WithReporter`). The command line passes its renderer;
`bt serve` passes one reporter per request, so warnings reach the right
response.

## Presentation

- `presentation/ops` is the one table of operations both front ends offer:
  each one's parameters, summary, use case, and result, which prints as
  text and encodes as JSON. Help, usage lines and the serve method list are
  generated from it.
- `presentation/cli` maps command-line words onto operations and renders
  their results as text or as a JSON envelope. It also maps errors to exit
  codes.
- `presentation/serve` maps `bt serve` requests onto the same operations;
  see [the design](design/bt-serve.md).
- `presentation/jsonapi` defines every JSON shape in
  [the JSON API](JSON_API.md) and maps domain and application values to
  them. Changing it changes the public contract; the golden files in
  `presentation/cli/testdata` catch any change to the output.
- `presentation/input` parses values given as text, such as adapter settings
  and hex data, the same way for both.

## Infrastructure

| Package | Does |
| --- | --- |
| `infra/platform` | The per-OS `Radio` and adapter control |
| `infra/ble` | BLE scanning and GATT, and the GATT host drivers use |
| `infra/bluez` | BlueZ D-Bus helpers |
| `infra/btsock` | Linux Bluetooth socket I/O |
| `infra/l2cap`, `infra/rfcomm` | The L2CAP and RFCOMM channels drivers open |
| `infra/hid` | HID collections for drivers (Windows) |
| `infra/battery` | Batteries the OS reports, and the Windows battery helper |
| `infra/sysprofiler` | A safe reader of macOS `system_profiler` |
| `infra/drivers` | Installs, matches, and runs drivers over the driver protocol |

Drivers do not guess what the machine can do from its operating system.
Hosts that know a channel cannot open implement `drivers.Availability`, and
each driver request carries the list. The macOS L2CAP host, for example,
reports the Apple audio channel on macOS 27 and later, and after any refusal.

## Errors

Expected failures are errors: `domain.Error` values with a stable code from
[the JSON API](JSON_API.md), a message, and whether trying again may help.
Each layer has one job with them:

| Layer | Does |
| --- | --- |
| Domain | Defines the codes, and fails its own rules: a device query matching nothing or several devices, invalid property input |
| Application | Fails use cases (`unsupported`, `driver_required`), and turns a bare context error into `timeout` or `canceled` |
| Infrastructure | Translates every OS, socket, D-Bus and driver failure into a code where it happens, keeping the original as the cause. Anything left untranslated reaches people as `internal`, so that code means a bug in Betty |
| Presentation | Maps codes to exit statuses and JSON errors, and adds advice in its own terms, such as `--timeout` for the command line and `timeout_ms` for `bt serve` |

Messages below presentation never name a flag or a command, since the same
error reaches the command line, `bt serve` and drivers.

Panics are bugs. The command line and each `bt serve` request recover them
as an `internal` error, with the stack shown under `--verbose`, so a bug
exits 1 instead of crashing, and fails one request instead of the session.
Goroutines that run port calls on their own, such as a scan, recover
theirs too, since a panic there would otherwise end the process. Drivers
recover theirs in the driver SDK.

## Tests

- Domain rules are tested in `internal/domain`.
- Use cases are tested in `internal/app` against fakes of every port,
  including drivers that accept, decline and fail.
- The command line and `bt serve` are tested in `presentation/cli` against
  fakes of the ports, with golden files pinning their exact output.
- Each infrastructure package tests its own platform code.
