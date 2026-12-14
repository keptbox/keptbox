# En una Raspberry Pi

Una Raspberry Pi 4 o posterior es un buen hogar para KeptBox: pequeña, silenciosa y barata de tener siempre encendida.
Usa un sistema de **64 bits**: `uname -m` tiene que devolver `aarch64`.

::: tip Nuevo
La versión para Pi se ha probado en un emulador, todavía no en muchas reales. Si algo no funciona en la tuya, por favor
[cuéntanoslo](https://github.com/keptbox/keptbox/issues).
:::

1. **Conecta un disco** y úsalo para tus archivos. Una tarjeta de memoria es pequeña y se desgasta; un disco USB o un SSD es mejor.
   En [Qué disco elegir](/start/disk) se explica qué sistema de archivos usar y cómo montarlo al arrancar.
2. **Instala KeptBox** [con Docker](/start/docker), que es lo más sencillo en una Pi, o
   [sin Docker](/start/linux), usando el archivo que termina en `linux-arm64`.
3. Sin Docker, las caras en las fotos y las miniaturas de vídeos y PDF necesitan algunos paquetes del sistema:

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Después, reinicia KeptBox.

La primera vez que lee una biblioteca grande de fotos, la Pi estará ocupada un buen rato. Puedes seguir usándola mientras tanto.
