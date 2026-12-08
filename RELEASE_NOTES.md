# IC-RADIO v0.19.0

Windows console for local USB CI-V and remote LAN control of the Icom IC-7300 and IC-7300MK2.

## Highlights

- Read the LiebeWH USB dial (`1189:8890`) through WinUSB on multimedia interface `MI_04`. This mode requires associating WinUSB with that interface in Windows so the dial can tune without changing the system volume.
- Use the displayed **PASO** value for USB dial and keyboard tuning. The assigned button alternates the same control between 10 Hz and 1 kHz.
- Add an optional foreground volume-command block for standard HID mode. Its effectiveness depends on how Windows routes the device's multimedia events.
- Run the double-click build launcher with a per-user toolchain, including when Go and GCC are absent from the Explorer process's PATH.

## Download

Extract `IC-RADIO-Windows-x64-v0.19.0.zip` and run `ic-radio.exe`. Keep the `runtime` folder and updater alongside the executables. To update an existing portable build, open **CFG → Actualizaciones**.
