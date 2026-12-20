# IC-RADIO v0.23.6 | Icom IC-7300 / IC-7300MK2

## Novedades

- En **Remote-IP a través del servidor**, la frecuencia TX y el sombreado del ancho de filtro en el FFT mantienen el último valor confirmado si se retrasa una lectura CI-V. Tras seis segundos sin refrescarse, esos indicadores se atenúan.
- Al cambiar de VFO, modo o filtro se espera la lectura correspondiente antes de dibujar el nuevo estado. El cliente da prioridad a la consulta del ancho de un filtro SSB recién seleccionado.
- El diseño, el USB local, la conexión directa a la MK2 y las comprobaciones de seguridad del PTT conservan su comportamiento.

## Instalación

- **Windows x64.** Usa **CFG → Actualizaciones** o descarga el ZIP. Para probar estas mejoras por Tailscale, basta con actualizar el cliente si el servidor ya está en la v0.23.5.
- **Android.** Se mantiene IC-RADIO Android 0.5.1.
