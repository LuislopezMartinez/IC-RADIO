# IC-RADIO v0.23.8 | Icom IC-7300 / IC-7300MK2

## Novedades

- El servidor arranca en DTR por defecto y comprueba USB SEND por CI-V antes de abrir los puertos de red. En la MK2 verifica también la interfaz USB A o B.
- Si USB SEND necesita un ajuste, la consola pregunta **[S/n]**. Enter aplica el cambio y el servidor lo verifica antes de aceptar conexiones. Con **n**, el usuario conserva la configuración de la emisora y el PTT remoto queda deshabilitado hasta verificar el ajuste correcto.
- En el cliente, **PTT DTR** queda fijo en CFG para Local USB. En Remote-IP, el servidor conectado a la emisora controla la línea física de PTT.

## Instalación

- **Windows x64.** Usa **CFG → Actualizaciones** en el equipo remoto. Actualiza también el servidor del PC conectado a la emisora y vuelve a arrancarlo para comprobar USB SEND.
- **Android.** Se mantiene IC-RADIO Android 0.5.1.
