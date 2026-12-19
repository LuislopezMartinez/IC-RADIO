# IC-RADIO v0.23.3 | Icom IC-7300 / IC-7300MK2

## Novedades

- **CFG → Copia emisora** guarda en JSON una copia parcial de las memorias, la modulación, los filtros y los ajustes de recepción compatibles por Local USB o Remote-IP. La restauración muestra los cambios y permite elegir categorías antes de escribir en la emisora en RX. Los ajustes de red, la dirección CI-V y la calibración quedan fuera.
- **PTT en Remote-IP** distingue la preparación de TX, la confirmación de TX y la vuelta a RX. Escape solicita RX y mantiene abierta la consola.
- **Potencia en Remote-IP.** La barra y el medidor analógico comparten una lectura suavizada de Po. Si caduca, se muestra como no disponible. El ajuste de RF permanece visible mientras se transmite.
- **Audio TX en Remote-IP.** Un búfer corto reduce los descartes cuando el envío se ocupa. La ganancia se conserva.
- El servidor incluido amplía los comandos compatibles con la copia parcial de una IC-7300 clásica. Actualiza el cliente y el servidor para usar esa función a través del puente.

## Descargas

- **Windows x64.** Extrae IC-RADIO-Windows-x64-v0.23.3.zip y ejecuta ic-radio.exe. Conserva la carpeta runtime junto a los ejecutables. También puedes usar **CFG → Actualizaciones**.
- **Android.** Sigue disponible el APK de depuración de **IC-RADIO Android 0.5.1**.
