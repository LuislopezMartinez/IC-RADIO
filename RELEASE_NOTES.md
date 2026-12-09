# IC-RADIO v0.20.0 | Icom IC-7300 / IC-7300MK2

## Novedades

- La app IC-RADIO para Android 0.4.1 permite escuchar la recepción, usar el micrófono del móvil y accionar el PTT desde la misma red local. La consola Windows aplica los perfiles de audio RX y TX.
- Las rutas de audio RX y TX se seleccionan por separado. El PTT del móvil usa el modo **MANTENER** o **ENCLAVAR** configurado en la consola y muestra TX cuando la emisora lo confirma.
- El emparejamiento se puede hacer por QR o introduciendo la IP, el puerto y la clave. La app intenta recuperar una conexión interrumpida y la consola libera el PTT si se pierde el enlace o el flujo del micrófono durante TX.

## Descargas

- **Windows x64.** Extrae `IC-RADIO-Windows-x64-v0.20.0.zip` y ejecuta `ic-radio.exe`. Conserva la carpeta `runtime` y el actualizador junto a los ejecutables. También puedes actualizar desde **CFG → Actualizaciones**.
- **Android 8 o posterior.** Instala `IC-RADIO-Android-v0.4.1.apk`, firmado con la clave de depuración. Para usarlo, conecta la emisora por USB al PC y selecciona el modo **Local** en IC-RADIO. Conecta el PC y el móvil a la misma LAN de confianza, activa **CFG → MICRÓFONO ANDROID** y escanea el QR desde la app.
