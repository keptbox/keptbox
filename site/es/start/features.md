---
description: "Todo lo que hace KeptBox, en una lista: archivos, fotos con caras, mapa y álbumes, copia de seguridad del teléfono, programas para Windows, macOS y Linux, uso compartido, música, una caja fuerte cifrada y copias de seguridad del servidor."
---

# Todo lo que hace

KeptBox es un pequeño servidor tuyo para archivos, fotos, copia de seguridad del teléfono y música. Esta es la lista completa, con la página que explica más de cada cosa. Todo es
gratis, y todo está en la versión que descargas hoy.

| Dónde | Qué hay |
|---|---|
| Servidor | Linux en un PC de 64 bits o procesador ARM, con o sin Docker. Basta con una Raspberry Pi 4 o 1 GB de memoria |
| Navegador | La aplicación web, en cualquier ordenador, teléfono o tableta. Viene con el servidor |
| Android | Una aplicación para Android 7.0 o posterior |
| Windows, macOS, Linux | Un [programa](/use/computer) que mantiene las carpetas iguales en el ordenador y en el servidor, o solo hace copia de seguridad de ellas |
| iPhone, iPad | La aplicación web en el navegador. Una aplicación propia está [en camino](/about/roadmap) |

## Fotos y vídeos {#photos-and-videos}

- Una **cronología** de cada foto y vídeo, por día, mes y año, esté en la carpeta que esté. [Más](/use/photos)
- Las **personas** que aparecen: KeptBox encuentra las caras en tu propio servidor, tú les pones nombre.
- El **mapa** de dónde se hicieron.
- **Álbumes**, también compartidos en los que otras personas de tu servidor añaden sus fotos.
- **Un día como hoy**: fotos de esta fecha en años anteriores.
- **Buscar** por las palabras escritas en una imagen, como en un recibo o un cartel, y en la aplicación también por persona, álbum, fecha y nombre de archivo.
- **Limpieza**: fotos casi iguales, borrosas, capturas de pantalla, archivos idénticos, las más grandes y las más antiguas.
- **Fotos en movimiento**, una **presentación**, girar y recortar con vuelta atrás, y los detalles de la cámara.
- Los **vídeos** se reproducen sin descargarlos primero y siguen donde lo dejaste; en la aplicación también en una ventana pequeña o con la pantalla apagada.
- Una **[carpeta bloqueada](/use/locked-folder)** detrás de tu huella, para lo que nadie debería encontrarse.
- La aplicación guarda toda la cronología en el teléfono, así que está ahí al instante, y también sin conexión.

## Copia del teléfono {#phone-backup}

- **Las fotos y vídeos nuevos** van a tu servidor solos, también con la aplicación cerrada. [Más](/use/phone-backup)
- **Cualquier otra carpeta** también, como WhatsApp, grabaciones o descargas, cada una con sus propios horarios y su propia elección de archivos.
- Nada se envía dos veces, y una subida cortada continúa donde se quedó.
- **Solo Wi-Fi**, un límite de datos móviles, solo mientras se carga: tú decides.
- **Carpetas a tu gusto**: por álbum, por año, mes o día.
- **Liberar espacio** quita fotos del teléfono cuando tu servidor ha comparado su copia con la del teléfono, byte a byte.
- Una copia puede ir a una **carpeta que alguien comparte contigo**, para que las fotos de una familia se junten.

## Archivos {#files}

- **Archivos de cualquier tamaño**. Las subidas continúan después de una interrupción. [Más](/use/files)
- **Se abren en el navegador**: PDF, Word, Excel, PowerPoint, imágenes, vídeo, música, texto, notas Markdown, archivos zip y modelos 3D.
- **Buscar** por nombre y dentro de los documentos.
- **Archivos sin conexión** en el teléfono.
- **[Deshacer](/use/undo)**: una papelera, versiones antiguas y Rebobinar, que devuelve una carpeta entera a como estaba en un día anterior.
- **[WebDAV](/use/webdav)** para gestores de archivos, rclone y otros programas.

## En tu ordenador {#on-your-computer}

- Un programa para **[Windows, macOS y Linux](/use/computer)**: carpetas iguales en los dos sentidos, o solo copia de seguridad.
- Escritorio, Documentos e Imágenes en tu servidor con un interruptor.
- Iconos de estado en los archivos, KeptBox junto a tus discos y **Enviar a KeptBox** desde el gestor de archivos.
- Subcarpetas y tipos de archivo que puedes dejar fuera, límites de velocidad y una pausa con batería.
- **Archivos bajo demanda** en Linux: se muestra cada archivo y se descarga cuando lo abres.

## Música {#music}

- Tus canciones por álbum, artista y carpeta, con sus carátulas. [Más](/use/music)
- Álbumes propios, una cola, un temporizador de sueño, canciones guardadas sin conexión y controles en la pantalla de bloqueo del teléfono.

## Compartir {#sharing}

- **Enlaces** para cualquiera, con contraseña, fecha de caducidad y un límite de descargas. [Más](/use/sharing)
- **Enlaces para subir**, donde personas sin cuenta pueden añadir archivos, solo de los tipos que permitas.
- **Carpetas y álbumes para personas de tu servidor**, para mirar, añadir, editar o eliminar. Una carpeta compartida puede aparecer en sus propias Fotos.

## Privado y seguro {#private-and-safe}

- Una **[caja fuerte cifrada](/use/vault)**: se cifra en tu dispositivo antes de enviarse, así que ni tu servidor puede leerla. Los teléfonos y ordenadores pueden hacer copia de carpetas en ella mientras está bloqueada.
- **[Claves de acceso e inicio de sesión en dos pasos](/use/signing-in)**, una lista de tus dispositivos y una contraseña de aplicación para cada programa.
- **Sin telemetría, sin anuncios, sin cuenta con nosotros.** [Qué sale de tu servidor](/about/security)

## Para quien administra el servidor {#for-whoever-runs-the-server}

- **Un programa**, con la aplicación web y la base de datos (SQLite) dentro. [PostgreSQL](/run/database) si lo prefieres.
- **[Una cuenta para cada persona](/run/people)**, con un límite de almacenamiento.
- **[Varios discos](/run/disks)**, también los que ya tienen archivos: se muestran tal como están.
- **[Un SSD para la base de datos](/start/disk)** y las miniaturas, si quieres, y un disco grande para los archivos. Este último puede seguir en reposo mientras navegas por KeptBox.
- **[Una copia de seguridad cada noche](/run/backups)** en otro disco o una copia cifrada en uno de los cerca de 70 servicios en la nube. También funciona con Docker. En cada copia, KeptBox vuelve a leer algunos archivos para comprobar que estén completos.
- **[Actualizaciones firmadas](/run/updates)**, con vuelta atrás a la versión anterior.
- **[Mudarse](/use/bring-in)** desde Nextcloud, ownCloud, Immich, Dropbox, Google Takeout o un NAS. Desde Immich vienen también los álbumes, los favoritos y los nombres de las personas.
- Diez idiomas: inglés, turco, árabe, chino, francés, alemán, japonés, portugués, ruso y español.

## Lo que deja fuera {#what-it-leaves-out}

KeptBox no tiene calendario, contactos, correo ni chat. Muestra documentos de Office y no los edita. Reproduce los vídeos tal como se grabaron y no los convierte.
Las fotos se respaldan solas desde Android; desde un iPhone las subes en el navegador.

## Y si dejas de usarlo {#and-if-you-stop-using-it}

Cada archivo es un archivo normal en una carpeta normal de tu disco. [Cómo irte](/about/leaving)
