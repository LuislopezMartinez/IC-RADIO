# IC-RADIO v0.22.1 | Icom IC-7300 / IC-7300MK2

## Novedades

- La consola da tiempo al búfer de audio para reproducir la última nota del Roger Beep antes de soltar el PTT local. Si la reproducción se interrumpe, la consola libera el PTT al vencer el plazo de la secuencia.
- Escape y el límite de transmisión liberan el PTT local sin esperar al Roger Beep. La liberación también cubre el PTT accionado desde Android. Si la consola no consigue soltar el PTT, cierra el puerto USB e informa del error.
- La preescucha de señales queda deshabilitada durante la transmisión.

## Descargas

- **Windows x64.** Extrae `IC-RADIO-Windows-x64-v0.22.1.zip` y ejecuta `ic-radio.exe`. Conserva la carpeta `runtime` y el actualizador junto a los ejecutables. También puedes actualizar desde **CFG → Actualizaciones**.
- **Android 8 o posterior.** Se incluye el APK de depuración de **IC-RADIO Android 0.4.2**. El audio y el PTT del móvil se usan con la consola en modo **Local**.
