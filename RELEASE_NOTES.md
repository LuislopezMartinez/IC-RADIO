# IC-RADIO v0.23.5 | Icom IC-7300 / IC-7300MK2

## Novedades

- En **Remote-IP a través del servidor**, los indicadores conservan el último ajuste confirmado mientras se actualizan por red. Esto reduce el parpadeo de controles como SPLIT, RIT, AGC, filtros y potencia.
- El puente agrupa consultas repetidas, da prioridad a los cambios del operador y consulta con más frecuencia el estado RX/TX de la emisora por USB.
- El PTT distingue entre una falta de confirmación CI-V y una interrupción de audio. En la prueba automatizada se mantuvo el audio TX, se interrumpió la confirmación CI-V y el puente devolvió la emisora simulada a RX.

## Instalación

- **Windows x64.** Usa **CFG → Actualizaciones** o descarga el ZIP. Para probar las mejoras por Tailscale, actualiza el cliente remoto y el servidor del PC conectado a la emisora. Si el servidor está abierto, ciérralo antes de actualizar y vuelve a iniciarlo después.
- **Android.** Se mantiene IC-RADIO Android 0.5.1.
