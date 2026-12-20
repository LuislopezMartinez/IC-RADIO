# IC-RADIO v0.23.4 | Icom IC-7300 / IC-7300MK2

## Novedades

- La consola del servidor separa los parámetros del enlace USB con la emisora de los del enlace Remote-IP con IC-RADIO. Indica que el servidor escucha en la dirección CI-V virtual B6h y muestra las IP, los puertos UDP y el usuario que se usan en CFG.
- IC-RADIO reconoce el puente del servidor y usa su dirección virtual B6h automáticamente. Puedes conservar la dirección CI-V física configurada en la emisora.
- El servidor distingue una IC-7300 de una IC-7300MK2 conectada por USB para consultar los ajustes de modulación y copia parcial que corresponden a cada modelo.
- La comprobación de modulación espera a que la radio responda al salir de standby antes de mostrar un aviso. Cualquier ajuste automático sigue requiriendo confirmación.

## Descargas

- **Windows x64.** Extrae IC-RADIO-Windows-x64-v0.23.4.zip y conserva la carpeta runtime junto a los ejecutables. Actualiza tanto el cliente como el servidor si usas Remote-IP a través del puente.
- **Android.** Se mantiene IC-RADIO Android 0.5.1.
