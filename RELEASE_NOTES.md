# IC-RADIO v0.23.0 | Icom IC-7300 / IC-7300MK2

## Novedades

- CFG ofrece **Local USB** y **Remote-IP**. Remote-IP conecta tanto a la MK2 como al servidor IC-RADIO. Las configuraciones del antiguo Remote-USB abren Remote-IP para revisar los datos del servidor.
- Remote-IP negocia Opus para RX y TX cuando se conecta a un servidor IC-RADIO. El enlace Wi-Fi con Android también negocia Opus. Si uno de los extremos no lo admite, se usa PCM.
- En Remote-IP puedes seleccionar **Altavoz Android (red)** en **Audio → Altavoces RX** y **Micrófono Android (red)** en **Audio → Micrófono TX**. La conexión directa entre la MK2 y el PC conserva el audio LPCM mono de 16 kHz. El audio local por USB mantiene su configuración.
- Android 0.5.1 muestra por separado el estado del enlace entre el móvil, el PC y la emisora y la fuente de micrófono TX. El PTT sigue en la pantalla principal y los datos de emparejamiento se abren desde **Configurar conexión**.
- CFG separa los botones de modo de las etiquetas de conexión y alinea los controles del mando USB y sus atajos.

## Descargas

- **Windows x64.** Extrae `IC-RADIO-Windows-x64-v0.23.0.zip` y ejecuta `ic-radio.exe`. Conserva la carpeta `runtime` junto a los ejecutables. También puedes actualizar desde **CFG → Actualizaciones**.
- **Android 8 o posterior.** Instala `IC-RADIO-Android-v0.5.1.apk`. Es un APK de depuración firmado para instalación manual. Opus requiere un dispositivo Android 10 o posterior con códecs compatibles.
