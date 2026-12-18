# Third-party notices

## WDSP 2.11

IC-RADIO can load the WDSP signal-processing library by Warren C. Pratt,
NR0V. The portable runtime in `runtime/wdsp.dll` was built from the official
TAPR/OpenHPSDR-wdsp source at commit
`e69de50d1d702216098019013899ad87534c64e0` (WDSP 2.11).

Source: https://github.com/TAPR/OpenHPSDR-wdsp

Portability patch: the Windows runtime replaces FFTW's `PATIENT` planner flag
with `ESTIMATE`. This removes the machine-specific, multi-minute wisdom build
at first start; it does not alter WDSP's filtering or neural-network code.

IC-RADIO also compiles `native/wdsp/ic_audio_bridge.c` into the DLL. This thin
GPL adapter sends already-demodulated USB PCM directly through WDSP's NNR,
EMNR, ANF and SNBA stages instead of using its SDR I/Q demodulation channel.

License: GNU General Public License, version 2 or later. A copy is included in
`THIRD_PARTY_LICENSES/WDSP/GPL-2.0.txt`.

## FFTW 3

`runtime/libfftw3-3.dll` is the double-precision FFTW runtime used by WDSP. It
was built and packaged by the MSYS2 mingw-w64-ucrt-x86_64-fftw package.

Source: https://www.fftw.org/

License: GNU General Public License, version 2 or later. A copy is included in
`THIRD_PARTY_LICENSES/FFTW/GPL-2.0.txt`.

## DX cluster reference data

The DXCC prefix and exception table comes from Jim Reisert (AD1C)'s Big CTY
release of 14 November 2026. See [Big CTY](https://www.country-files.com/bigcty/)
and the bundled [copyright notice](internal/dxcluster/data/copyright.txt).

The DXCC entity-to-country-code mapping comes from
[K0SWE's DXCC JSON](https://github.com/k0swe/dxcc-json) under the
[Apache License 2.0](internal/dxcluster/data/dxcc-LICENSE.txt).
Flag PNGs come from [Flagpedia](https://flagpedia.net/download/api).

## Opus

The optional Windows audio codec uses [Xiph.Org libopus 1.6.1](https://opus-codec.org/downloads/).
The [BSD license](THIRD_PARTY_LICENSES/opus/COPYING) is included.

## QR pairing

The Windows QR encoder uses [go-qrcode](https://github.com/skip2/go-qrcode).
The [MIT license](THIRD_PARTY_LICENSES/go-qrcode/LICENSE) is included.

The Android scanner uses [ZXing Android Embedded](https://github.com/journeyapps/zxing-android-embedded)
and [ZXing](https://github.com/zxing/zxing), both under the
[Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0).
