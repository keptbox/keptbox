# Traer archivos

En *Ajustes → Archivos → Traer archivos*, KeptBox trae tus archivos desde donde estén ahora. Todo llega a una nueva
carpeta en Mis archivos, y en el origen no cambia nada. El proceso sigue en segundo plano, así que puedes cerrar la página.

<Shot name="bring-in" alt="Traer archivos: elige dónde están" />

## Desde Nextcloud, ownCloud o un NAS {#from-nextcloud-owncloud-or-a-nas}

Introduce su dirección WebDAV, tal como aparece en sus propios ajustes, junto con tu nombre de usuario y contraseña. Solo se usan para esta importación
y no se guardan.

## Desde Google {#from-google}

1. En [takeout.google.com](https://takeout.google.com), elige Drive y Google Photos, en archivos `.zip`.
2. Cuando Google haya creado los archivos zip, descárgalos y súbelos a Mis archivos.
3. Elige uno de ellos en *Traer archivos*. Las fotos conservan la fecha en que se hicieron.

## Desde Immich {#from-immich}

Introduce la dirección con la que abres Immich y una clave API: en Immich, en *Account settings → API keys → New API key*. La clave debe poder leer activos, álbumes y el usuario, y descargar activos; solo se usa para esta importación y no se guarda. Si Immich se ejecuta en el mismo servidor que KeptBox, usa su dirección de red (como `http://192.168.1.20:2283`), no `localhost`.

Las fotos y videos llegan a una carpeta llamada *From Immich*, una carpeta por cada año, con la fecha en que se tomaron. Los álbumes se convierten en álbumes con los mismos nombres, y los favoritos siguen siendo favoritos. Los elementos archivados también se traen; los de la papelera y la carpeta bloqueada no. Si lo ejecutas de nuevo más adelante, solo se trae lo nuevo: lo que ya está allí, con el mismo nombre y tamaño, no se trae dos veces.

Las personas que nombraste en Immich reciben los mismos nombres en *Personas*, una vez que KeptBox haya encontrado sus rostros. Las que están ocultas en Immich no.

## Desde Dropbox {#from-dropbox}

Esta opción solo aparece si quien administra el servidor ha configurado una [clave de aplicación de Dropbox](/run/settings). Abre Dropbox desde la ventana, autoriza
a KeptBox y pega el código que muestra.

## Desde un disco {#from-a-disk}

Si tienes muchos archivos, lo más rápido es copiarlos en el propio servidor dentro de `files/<username>/`, en la carpeta de datos. Aparecerán
solos. Si quieres que se queden en su propio disco, [conéctalo](/run/disks).
