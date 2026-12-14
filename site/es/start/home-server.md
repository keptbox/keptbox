---
description: Instala KeptBox en CasaOS, ZimaOS, Portainer, Dockge y otros sistemas de servidor doméstico con un solo archivo de Compose.
---

# En un sistema de servidor doméstico

CasaOS, ZimaOS y sistemas similares añaden a tu servidor una página con aplicaciones. Ejecutan aplicaciones Docker, así que también pueden ejecutar KeptBox.

## CasaOS y ZimaOS {#casaos-and-zimaos}

1. Abre la **App Store**, entra en **Custom Install** y elige el botón para importar.
2. Pega este archivo en **Docker Compose** y confirma:

<<< ../../../deploy/casaos/docker-compose.yml

3. Instálalo y abre KeptBox desde la página de inicio.

Tus archivos están en `/DATA/AppData/keptbox/data/files/<username>/`. Para guardarlos en otro disco, antes de instalar cambia la parte que va antes de `:` en el volumen; por ejemplo, cambia `/DATA/AppData/keptbox/data` por `/mnt/hdd/keptbox`.

::: tip En la propia tienda
KeptBox aún no está en sus tiendas de aplicaciones. Estará disponible en ellas después del primer lanzamiento.
:::

## Portainer, Dockge y otros {#portainer-dockge-and-others}

Cualquier sistema que acepte un archivo de Docker Compose puede ejecutar KeptBox. Crea una pila nueva y pega esto:

<<< ../../../deploy/compose.yml

La carpeta `./data` quedará al lado del archivo de la pila. Si quieres tus archivos en otro sitio, escribe una ruta completa en su lugar.

A continuación: [Primeros pasos](/start/first-steps).
