# Micrófono Android para IC-RADIO

El móvil reproduce la recepción por su altavoz y envía el micrófono a la consola Windows para transmitir. El audio pasa por los perfiles RX y TX de IC-RADIO. La consola aplica **MANTENER** o **ENCLAVAR** según su configuración PTT.

## Conexión

1. Instala el APK de depuración en un teléfono con Android 8 o posterior. Conecta el teléfono y el PC a la misma LAN.
2. Abre IC-RADIO normalmente. En **CFG → MICRÓFONO ANDROID**, pulsa **HABILITAR**. El panel muestra la IP del PC y el puerto `7301`. Usa **MOSTRAR CLAVE** o **COPIAR CLAVE** si necesitas introducirla a mano. IC-RADIO recordará el ajuste y volverá a abrir el puerto al arrancar.

3. Usa el modo **Local** de IC-RADIO. Conecta la emisora por USB con CI-V activo. En **Audio**, selecciona la entrada RX de la emisora y la salida TX hacia ella. Comprueba que IC-RADIO recibe audio y que la emisora tiene seleccionada la modulación por USB para el modo utilizado.
   En **Audio TX → Entrada**, selecciona **Micrófono Android (red)** para usar el micro del móvil. En **Audio RX → Altavoces**, selecciona **Altavoz Android (red)** para escuchar en el móvil. Las dos rutas son independientes y se guardan. Si dejas un micro de Windows como entrada TX, el botón PTT del móvil usa ese micrófono.
4. El QR aparece en **CFG → MICRÓFONO ANDROID** al habilitar la conexión. Si aparecen varias IP, usa **SIGUIENTE IP** para elegir la dirección del PC en la red del teléfono. En el móvil, pulsa **Escanear QR**, concede permiso a la cámara y apunta al código. La app rellena los datos y se conecta. También puedes escribir la IP, el puerto `7301` y la clave a mano y pulsar **Conectar**.
   Concede el permiso de micrófono para transmitir. Si Windows pide acceso para IC-RADIO, permite la conexión en la red privada.
5. Espera a **RX** para escuchar y usar el PTT. Con **MANTENER**, mantén pulsado hasta que aparezca **TX**, habla y suelta para volver a RX. Con **ENCLAVAR**, toca una vez para activar TX y otra para volver a RX. **TX** aparece cuando la emisora lo confirma por CI-V.

Las rutas de Android muestran **DESCONECTADO** si el teléfono pierde el enlace. IC-RADIO conserva la selección. La app permanece en vertical y mantiene la pantalla encendida mientras está visible. Si se corta un enlace que ya se había autenticado, la app intenta reconectar hasta que pulses **Desconectar** o la cierres.

Al perder el foco, la app cancela el PTT sin cerrar el enlace. Si se corta la conexión o el flujo del micrófono Android durante TX, la consola libera el PTT. Después de reconectar hace falta pulsar de nuevo. La app recuerda la última IP, el puerto y la clave aceptados por el PC y cifra la clave almacenada con Android Keystore. El enlace por red utiliza TCP sin cifrar. Usa una LAN de confianza y mantén el puerto fuera de Internet.

## IC-7300MK2

En la IC-7300MK2, comprueba que **USB SEND** corresponda al puerto y la línea DTR/RTS seleccionados en IC-RADIO. Si aparece TX pero no sale la voz del móvil, comprueba **SET → Connectors → MOD Input**. La fuente del modo activo (**DATA OFF MOD** para voz sin modo de datos, **DATA MOD** con el modo de datos activo) debe incluir USB.

## Compilación

Abre el directorio `android` en Android Studio o ejecuta desde él `gradle :app:assembleDebug` con Gradle 8.9, JDK 17 y el SDK y Build Tools 35. El APK queda en `app/build/outputs/apk/debug/app-debug.apk`. La consola Windows se compila con `build-radio-windows.ps1` en la raíz.
