# IC-RADIO v0.23.7 | Icom IC-7300 / IC-7300MK2

## Novedades

- En **Remote-IP a través del servidor**, el puente sigue consultando la frecuencia por USB durante la transmisión.
- Si una lectura de frecuencia se retrasa, el cliente mantiene la sesión mientras sigan llegando datos CI-V válidos.
- La protección del PTT sigue actuando por separado. Las pruebas verifican la vuelta a RX cuando se pierde la confirmación de TX o se interrumpe el audio del micrófono.
- Local USB y la conexión directa a la MK2 conservan su comportamiento.

## Instalación

- **Windows x64.** Usa **CFG → Actualizaciones** en el equipo remoto. Actualiza también el servidor del PC conectado a la emisora para que siga consultando la frecuencia durante TX. Cierra el servidor antes de sustituir su ejecutable y vuelve a iniciarlo con sus parámetros habituales.
- **Android.** Se mantiene IC-RADIO Android 0.5.1.
