# Deshacer errores

## La papelera {#the-trash}

Lo que eliminas va a la **Papelera** y se queda ahí durante 30 días. Recupéralo con **Restaurar**. Lo que borras por
[WebDAV](/use/webdav) también va ahí. Solo la [caja fuerte](/use/vault) no tiene papelera.

## Versiones anteriores {#old-versions}

Cuando se reemplaza un archivo, se conserva el anterior. Haz clic derecho en el archivo y elige **Historial de versiones…** para ver una
versión anterior, descargarla o restaurarla. Las versiones se guardan durante 90 días, y las tres más recientes de cada archivo mientras el archivo exista.

Tu administrador puede cambiar [cuánto tiempo](/run/settings) se conservan ambas cosas.

## Rebobinar {#rewind}

**Rebobinar** muestra tus archivos tal como estaban en el momento que elijas. Está en el menú de la izquierda; en la aplicación está en **Ajustes**.
Para una sola carpeta, abre su menú ⋮ y elige **Volver a una fecha…**: el calendario marca entonces los días en que algo cambió en esa carpeta.

<Shot name="rewind" alt="Mis archivos tal como estaban una tarde anterior" />

Abre una carpeta ahí, mira los archivos como estaban y recupera alguno. O pulsa **Dejarlo como estaba entonces** para toda la
carpeta. Antes te dice qué cambiaría, y también se puede deshacer: lo que reemplaza se guarda como versión, y
lo más nuevo va a la papelera.

Así es como vuelves atrás cuando un programa ha cambiado o cifrado miles de archivos.

No puede hacerlo todo:

- Los archivos modificados directamente en el disco del servidor no tienen versiones. Se listan y no se tocan.
- Los archivos movidos y renombrados se quedan donde están ahora.
- Solo llega tan atrás como las versiones y la papelera.
- Devolver todo *Mis archivos* atrás deja intactos la caja fuerte y los discos añadidos. Devuelve atrás un disco, o una carpeta de ese disco, por su cuenta.

::: warning No es una copia de seguridad
Todo esto está en el mismo disco que tus archivos. Si el disco se estropea o te roban el servidor, necesitas una [copia de seguridad](/run/backups).
:::

## Cuando cambian muchos archivos a la vez {#when-many-files-change-at-once}

Si un programa cambia o elimina muchos archivos en poco tiempo, KeptBox lo dice en la parte superior de todas las páginas y en la aplicación. Aquí un programa
es el cliente de escritorio de un ordenador, algo conectado por WebDAV, un enlace público, un miembro de una carpeta compartida o algo que
trabaja en el propio disco. Lo que haces tú en el navegador o en la aplicación no cuenta.

- **Fui yo** quita el aviso.
- **Recuperarlos** primero dice cuántos archivos volverían, y luego lo hace. Solo se tocan los archivos de los que habla el aviso.

Si no fuiste tú, detén primero lo que lo hizo: apaga ese ordenador o cierra su sesión en *Ajustes → Dispositivos*.
