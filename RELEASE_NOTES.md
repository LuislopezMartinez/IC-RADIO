# IC-RADIO v0.21.0 | Icom IC-7300 / IC-7300MK2

## Novedades

- Android 0.4.2 mejora la gestión de la conexión y la cancelación del PTT. La consola comprueba que la emisora confirma TX por CI-V y libera el PTT si deja de recibir esa confirmación.
- El control remoto por LAN descarta órdenes caducadas y muestra errores de ejecución en la consola. El servidor cierra el puerto serie si falla la liberación del PTT.
- La pantalla **CFG** reorganiza los ajustes de conexión, PTT, mando USB y actualizaciones. El panel del micrófono Android permite mostrar o copiar la clave de emparejamiento.
- La guía de Android incluye los ajustes de **USB SEND** y **MOD Input** para el IC-7300MK2.

## Descargas

- **Windows x64.** Extrae `IC-RADIO-Windows-x64-v0.21.0.zip` y ejecuta `ic-radio.exe`. Conserva la carpeta `runtime` y el actualizador junto a los ejecutables. También puedes actualizar desde **CFG → Actualizaciones**.
- **Android 8 o posterior.** Instala `IC-RADIO-Android-v0.4.2.apk`, firmado con la clave de depuración. Usa la consola en modo **Local**, conecta el PC y el móvil a la misma LAN de confianza y escanea el QR de **CFG → MICRÓFONO ANDROID**.
