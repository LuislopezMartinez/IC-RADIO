# IC-RADIO

IC-RADIO is a Windows console dedicated to local and remote control of the Icom IC-7300 and IC-7300MK2. It combines USB CI-V radio control, real-time RX/TX audio processing, and USB PTT over DTR. Local USB connects directly over USB. Remote-IP connects over Ethernet to a MK2 or to the included server bridging a classic IC-7300 over USB.

![IC-RADIO Operation view showing the NOISE FLOOR slider and redesigned VFO controls](assets/screenshots/ic-radio-interface.png)

![IC-RADIO Audio view showing TX routing, meters, and filters](assets/screenshots/ic-radio-audio.jpg)

## Features

- Independent RX and TX audio routes with drop-down device selectors.
- Logarithmic spectrum, input/output meters, and draggable filter markers.
- Eleven-band graphic equalizer up to 10 kHz, with reset and bypass.
- Adjustable high-pass and low-pass voice filters.
- RX notch filter with draggable frequency, width, and depth controls.
- Portable WDSP 2.11 RX engine with NR2/NNR, automatic notch, impulse noise
  blanker, Standard/Premium models, and automatic fallback to the classic DSP.
- Sonic Sequencer for configurable PTT opening and closing cues, including
  tones, pauses, sweeps, Morse callsigns, three waveforms, and live RX preview.
- SSB voice emphasis and 50/75 µs FM de-emphasis.
- TX compressor, configurable noise reduction, output gain, and presence.
- TX echo with delay, feedback, mix, tone profiles, and quick presets.
- Formant-preserving voice shifter from -4 to +4 semitones.
- Natural, Balanced, and Intense voice-shifter modes, automatic level,
  consonant protection, voice activity bypass, clarity, and A/B monitoring.
- `MON` output for listening to processed TX audio through the RX headphones.
- Monitor clock-drift compensation and risky-route feedback detection.
- Progressive TX saturation protection with manual safety reset.
- Automatic 100% volume and unmute preparation for the radio USB endpoint.
- USB PTT over DTR with Hold and Lock modes, configurable shortcut, and
  emergency return to RX with Escape.
- Persistent independent RX/TX settings and three named global presets.
- Self-contained source tree: the DSP core and all Go dependencies are
  included locally under `vendor`.

## Compatibility

IC-RADIO targets the **Icom IC-7300** and **Icom IC-7300MK2**. Connect the radio to the Windows PC over USB and select its CI-V serial port. For audio and PTT, select the radio's USB recording and playback devices, set USB audio as the modulation source, and set the radio's USB SEND to DTR on the selected USB interface.

Use the CI-V address shown in your radio's settings. The IC-7300 factory address is `94h`. For the IC-7300MK2, consult the [Icom CI-V reference guide](https://www.icomjapan.com/support/manual/4486/) and enter the address configured on your radio.


## Windows installation

Download the Windows x64 ZIP from [GitHub Releases](https://github.com/LuislopezMartinez/IC-RADIO/releases/latest), extract it, and
run `ic-radio.exe`. Windows may display a warning because the executable is not
digitally signed.

Settings are stored in `%AppData%\IC-MIC\settings.json`.

### Updates

Versioned Windows portable builds check GitHub Releases at startup. Open **CFG → Actualizaciones** to view the release notes and choose **Instalar actualización**. End any transmission or SWR sweep before installing. Close the server first if it runs from the same folder. For a remote setup, run the updater on each PC whose local copy needs updating. Client settings and server settings in AppData are preserved.

Build a portable release with `build-radio-windows.ps1 -Version vX.Y.Z` and attach both the generated ZIP and its `.sha256` file to the matching GitHub release. Copies installed before the updater was included need one manual upgrade to a portable build that contains it.

> Headphones are recommended when using `MON`; loudspeakers can create acoustic
> feedback through the microphone.

## Building locally

Requirements: Go 1.22 or later, CGO, and a Windows-compatible C compiler. No
external IC-DSP checkout or Go module download is required.

```powershell
.\build-radio-windows.ps1
```

The portable release keeps `runtime/wdsp.dll` and `runtime/libfftw3-3.dll`
beside the application directory. To reproduce those native binaries from the
pinned official WDSP 2.11 source, install the MSYS2 UCRT64 GCC and FFTW
packages, then run:

```powershell
.\build-wdsp-windows.ps1
```

WDSP and FFTW are GPL components. See `THIRD_PARTY_NOTICES.md` and the license
copies under `THIRD_PARTY_LICENSES` before redistributing IC-RADIO.

## Local USB control

Open **CFG** to select the radio's USB COM port, then connect. The client uses DTR for USB PTT. On the radio, set **CI-V USB Port** to **Unlink from [REMOTE]**, **CI-V USB Baud Rate** to **115200**, and enable **CI-V Transceive** for immediate dial updates. Match the CI-V address in CFG to the address configured on your radio. Open the radio's **SCOPE** if sweep data does not appear. Close other applications that have opened the same COM port. For a PTT-only setup, turn off **CI-V USB** in CFG.

**Operación** shows the radio frequency, operating mode, filter, RX/TX state, and RF spectrum with a waterfall. Click a digit and scroll over the frequency readout to tune in that digit’s steps, with lower places rounded in the direction of the scroll. Right-click the readout for direct Hz or MHz entry and press Enter. Click the trace or waterfall to tune to a signal. Enable **PEAK** to display a per-bin peak trace that drops gradually after each pulse. Click the span control to cycle spans in Center mode. The spectrum displays the radio's **REF** level in dB when a recent CI-V reading is available. Click the meter to select a reading on the PC. In **S / Po** mode, the reading follows the radio's receive or transmit state. The meter selection on the radio's physical screen is not synchronized.

**Audio** selects the existing TX and RX processing profiles. **Capturas**, below TX and RX, records both sides of a QSO into a single file. Select MP3 (the default) or WAV, then click **Grabar**. On **Detener**, the suggested name uses the band and the recording's start time, for example `qso_20m_2026-12-26_184205_001.mp3`. Use the arrow keys to edit the name or press Escape to keep it. The capture list offers name, date, format and favorites filters, and opens recordings in the Windows default player. Files are stored in `%APPDATA%\IC-MIC\Capturas`.

**CFG** also contains PTT settings and the Sonic Sequencer.

On Windows, **CFG → Mando USB de sintonía** detects a USB dial by comparing the
input interfaces before and after you connect it. Click **Detectar mando** with
the dial unplugged, plug it in, then click **Comparar**. Select each action and
turn the dial or press its button to learn the event. In **Operación**, with the
window focused, the dial uses the current **PASO** value. The assigned button
switches **PASO** between 10 Hz and 1 kHz.
Windows can still act on standard multimedia or keyboard events.
The **Atajos de teclado** section can also bind the three tuning actions without
a detected dial. It accepts single keys such as F13, F14, and F15 from a remapper.

For the LiebeWH dial with USB ID `1189:8890`, **Usar WinUSB · LiebeWH** reads
the multimedia USB interface directly. Windows must bind WinUSB to
`USB\VID_1189&PID_8890&MI_04` for this mode, for example using
[Zadig](https://github.com/pbatard/libwdi/wiki/Zadig). Select only interface 4
and keep the composite parent and other interfaces on their existing drivers.
Once CFG shows the WinUSB connection, test the existing assignments or learn
the three actions. Enable **SINTONIZAR EN SEGUNDO PLANO** in **CFG → Mando USB**
to tune from the LiebeWH while another app has focus or IC-RADIO is minimized.
Background tuning uses the selected step and requires a connected radio in RX
in Local USB mode. The dial button and keyboard shortcuts remain
available in the foreground as before. To return to standard multimedia operation, restore the
HID driver on interface 4 in Device Manager and switch CFG back to HID.

In **Operación**, use **RF POWER** to adjust the radio's output setting over CI-V. **TUNER** toggles the internal tuner and **TUNE** starts a tuning cycle. In **CFG**, **VFO INICIAL** lets you choose A, B, or manual selection when connecting.

Use **RF GAIN**, **AF GAIN**, **SQL**, and **AGC** in Operación to adjust the receiver over CI-V. The **A=B** control asks for confirmation before sending the command to the radio. Band edge indicators mark the selected band on the RF display. Open **P.AMP / ATT** to select the preamp, attenuator, or off.

Use **NOISE FLOOR** in Operación to attenuate levels below a visual threshold on the RF trace and peak trace. The slider runs from −80 to −50 dB. IC-RADIO remembers the enabled state and threshold separately for each band and VFO. This is a display adjustment.

### DX Cluster

In **Operación**, turn on **CLUSTER** to load recent spots from DXFun for the
active band. Public spots refresh every minute. Right-click **CLUSTER** to
optionally add a live Telnet connection with your DXFun callsign.
**ZONA** filters the spotted station's DXCC region. Only recent spots within
the active band and visible sweep are shown. Spot labels descend from 0 to 10
minutes of age on the waterfall. Click a callsign or flag and choose **Tune** or **Open QRZ**. Click a grouped count to select a station first.

### Separate RX and TX tuning

**SPLIT** uses separate receive and transmit VFOs. **RIT** applies the offset to receive, and **ΔTX** applies it to transmit. Click the offset value for direct entry, use the wheel or the − and + controls to adjust it, and press **0** to clear it. The spectrum shows RX and TX markers when the radio reports both frequencies.

Open **FILTRO RX** to select FIL1, FIL2, or FIL3 and adjust the IF bandwidth when the radio reports it for the current mode. In SSB, the outer passband edge can also be dragged on the spectrum when available.


### SWR measurements

Open **TEST** in the spectrum controls to see the SWR graph and select the frequency step and number of points. Center the radio on the frequency you want to measure. The sweep requires the radio in receive, with SPLIT and ΔTX off, USB or LSB with USB modulation, and **USB Audio CODEC** as the Audio TX output. The sweep transmits a test tone. Use a suitable antenna or dummy load and check that the sweep frequencies are clear and allowed before pressing **INICIAR**. Press **DETENER** or Escape to cancel.

Completed sweeps are saved per band. Use **SWR** to overlay the saved sweep on the RF spectrum.

![IC-RADIO SWR graph with simulated data](assets/screenshots/ic-radio-swr.png)


### TX telemetry

During transmission, Operación displays output power, SWR, ALC, supply voltage and current, and compressor level when reported by the radio. The TX indicators are smoothed for readability. The Po needle, bar and numeric readout rise quickly and fall gradually between voice peaks. The numeric SWR readout shows the latest valid radio measurement. During TX, the console also shows a live RF spectrum when the radio provides a current TX sweep over CI-V. The RX waterfall resumes in receive.

![IC-RADIO transmit telemetry with simulated readings](assets/screenshots/ic-radio-tx.png)

## Remote control via the local server

The Windows ZIP includes `ic-radio-server.exe`. Run it on the Windows PC connected to the IC-7300 or IC-7300MK2, select the USB COM port and CI-V address, and set an access password. The default PTT line is DTR. The server reads USB SEND over CI-V before enabling remote PTT. On the MK2, USB SEND must also match the selected USB serial interface (A or B). A radio configured for RTS requires the explicit `-ptt-line RTS` option. Run `ic-radio-server.exe -h` for the available options. If multiple matching USB audio devices are present, start the server interactively and choose the radio RX input and TX output. The server remembers the selected device IDs. The remote client displays the server-side device names when available.

When started in a console with DTR selected, the server offers to correct a mismatched USB SEND setting immediately after password entry and before opening the network ports. Press Enter to accept or type `n` to skip. The server enables remote PTT after reading back the correct setting.

The [Android microphone](android/README.md) connects by Wi-Fi to the local Windows console. It plays RX audio, sends microphone audio through the console's TX processing and follows its configured PTT mode.

In **CFG → REMOTE-IP**, enter the server PC's LAN address, the control port printed by the server, username `ic-radio` and your server password. Set the client CI-V address to `B6`. The server uses the configured USB address (normally `94`) to talk to the physical IC-7300. New configurations default to UDP ports `50001` for control, `50002` for CI-V and `50003` for audio. Existing installations retain the configured base port. Connect from the header. Use a private LAN or a VPN that preserves the client UDP ports. Icom LAN authentication does not encrypt the transport.

The bridge provides CI-V, spectrum, RX audio, and microphone TX and PTT when the selected USB audio devices and USB SEND are configured. The header uses CI-V over USB to turn the classic radio off and wake it again. The server stays reachable over the network while the radio is off. The automatic SWR test runs on the USB host and reports progress to the Remote-IP console. The server can still be started with `-legacy-http` for older clients. To migrate a console formerly set to Remote-USB, use Remote-IP and enter the server's UDP settings and credentials. Close other applications using the radio's COM port before starting the server.

### Direct IC-7300MK2 connection

On the radio, enable **Network Control** under **SET → Network → Remote Settings**, configure a network user and password, and restart the radio if prompted. In **CFG → REMOTE-IP**, enter the radio's LAN address and network credentials. The factory defaults are UDP control port `50001` and CI-V address `B6`. The app uses the CI-V and audio ports reported by the radio. Direct MK2 audio uses 16 kHz mono LPCM16 in both directions. The Remote-IP bridge and the Android Wi-Fi link negotiate 48 kHz mono Opus at a target bitrate of 24 kbps in both directions. Each link uses its existing 48 kHz mono LPCM16 format when Opus is unavailable on either end. Opus requires the bundled runtime/libopus.dll on Windows and compatible platform codecs on Android 10 or later. On Windows, Remote-IP saves the last successful password using DPAPI and associates it with the address, port and user.

With the radio powered on, select **CONECTAR** in CFG. Under **OPERACIÓN**, click the displayed frequency, enter Hz or MHz (for example, `14074000` or `14.074`), and press Enter. Click the mode to change it. The display reports the mode confirmed by the radio, including `-D` when data mode is active.

Remote-IP displays the MK2 spectrum and waterfall in the same **OPERACIÓN** view as USB mode. Click the trace or waterfall to tune to the selected frequency.


## PTT safety

IC-RADIO clears RTS and DTR when opening and closing the serial port. Escape
forces an immediate return to RX, and Hold mode returns to RX automatically if
the application loses focus.

## Credits

Created by EA3IWW. The embedded DSP core originates from IC-DSP. The interface
includes Inter and Black Ops One under the SIL Open Font License 1.1.
