# Betty compatibility evidence

This table records native hardware results. A blank or `Not tested` cell is not
a support claim. Add the Betty commit, operating-system build, Bluetooth adapter,
device firmware, and observed limitation to every test record.

## Generic Bluetooth v1 matrix

| Platform | OS build | Adapter | BLE peripheral | Classic device | Scan/list | Pair/unpair | Connect/disconnect | GATT discover/read/write/watch | Battery | Evidence |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| macOS | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | — |
| Linux / BlueZ | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | — |
| Windows 10 | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | Not tested | — |
| Windows 11 | Pro 10.0.26300 | Built-in (model not recorded) | Not tested | JBL Go 3 (A2DP), Magic Keyboard (HID) | Listing passes | Not tested | Pass for audio devices; a keyboard returns `unsupported` | Not tested | Magic Keyboard over HID while awake; DualSense not read ([#24](https://github.com/VladCuciureanu/Betty/issues/24)) | Manual runs, 2026-10-22 ([#20](https://github.com/VladCuciureanu/Betty/issues/20), [#24](https://github.com/VladCuciureanu/Betty/issues/24)) |

Known public-API limitations are listed in the
[README's platform section](README.md#platform-support). Device IDs are opaque
and platform-local; they are not portable Bluetooth addresses.

## Optional driver matrix

| Driver | Platform | OS build | Adapter | Device / firmware | Battery | Controls | Identity confidence | Evidence / limitation |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Apple Audio | macOS | 27.0.1 | Built-in (model not recorded) | AirPods Pro (2nd generation, USB-C), connected | Left/right from IOBluetooth; case from `system_profiler` | Not supported | Not tested | Encrypted BLE requires authorized System-keychain keys. AAP refused: `openL2CAPChannelSync` to PSM `0x1001` returns `kIOReturnError` (`0xe00002bc`), and an async open never completes. SDP (PSM `0x0001`) and AVRCP (`0x0017`) to the same AirPods fail the same way, in and out of a sandbox, so macOS refuses outgoing Classic L2CAP to them in general, not AAP alone. Manual run, 2026-12-18 ([#18](https://github.com/VladCuciureanu/Betty/issues/18)). |
| Apple Audio | Linux | Not tested | Not tested | Not tested | Not tested | Planned | Not tested | Native AAP hardware validation required. |
| Apple Audio | Windows | Not tested | Not tested | Not tested | Not tested | Not supported | Not tested | Windows exposes the AAP channel only to signed kernel-mode drivers; battery comes from advertisements, exact after key import. |
| Sony Headphones | macOS | Not tested | Not tested | Not tested | Not tested | Planned | Not tested | Native RFCOMM hardware validation required. |
| Sony Headphones | Linux | Not tested | Not tested | Not tested | Not tested | Planned | Not tested | Native RFCOMM hardware validation required. |
| Sony Headphones | Windows | Not tested | Not tested | Not tested | Not tested | Planned | Not tested | Native RFCOMM hardware validation required. |
| PlayStation Controllers | Windows | 11 Pro 10.0.26300 | Built-in (model not recorded) | DualSense (`0x0CE6`) | Pass: discharging and charging read correctly from extended reports | Not supported | Model (vendor and product ID) | Manual run, 2026-10-22 ([#133](https://github.com/VladCuciureanu/Betty/issues/133)). The calibration request answers in under 10 ms, but the controller was already in extended mode, so its switch from basic mode wasn't observed. DualSense Edge and DualShock 4 not tested. |

## Emulated end-to-end runs

These come from [the end-to-end suite](e2e/README.md), which runs `bt` against
scripted devices. They show that Betty works through each OS's Bluetooth stack.
They are **not** support claims: the scripted devices implement Betty's own
reading of each protocol, so they cannot prove that real devices behave the
same way.

| Platform | Link | How | Result | Evidence |
| --- | --- | --- | --- | --- |
| Linux / BlueZ 5.72 | Virtual (`/dev/vhci`), Ubuntu generic kernel in a VM | CI, every pull request | Scan, GATT read/write/notify, property watch, link drop, ambiguity, pairing, refused pairing, unpairing pass. Classic connect and disconnect and Sony battery, which were skipped here ([#116](https://github.com/VladCuciureanu/Betty/issues/116), [#100](https://github.com/VladCuciureanu/Betty/issues/100)), now run; CI hasn't recorded a result for them yet. | `.github/workflows/e2e-linux.yml` |
| Linux / BlueZ 5.85 | Virtual (`/dev/vhci`), Ubuntu 26.04 kernel 7.0 in a VM | Manual, 2026-11-03 | All 14 scenarios pass. | `e2e/linux/run-vm.sh` |
| Windows | Over the air, built-in radio to a USB dongle | Manual | Not run yet | — |
| macOS | Over the air, built-in radio to a USB dongle | Manual | Not run yet | — |

## Recording a run

Attach the native hardware workflow log or a local transcript containing:

1. `bt --version` and the source commit;
2. OS version and Bluetooth adapter identity;
3. device model and firmware;
4. schema-version-1 output with stable IDs and private keys redacted;
5. each attempted operation, its exit code, and whether state was verified;
6. cleanup confirmation, including unpairing disposable devices and uninstalling packages.

Never publish exported driver state, IRKs, advertisement keys, passkeys, or PINs.
