# Compartir

Haz clic derecho en un archivo o carpeta y elige **Compartir enlace…**. La ventana incluye las dos opciones: enlaces para cualquiera y personas con una
cuenta en tu servidor.

<Shot name="share" alt="Compartir una carpeta: un enlace o una persona de este servidor" />

## Con un enlace {#with-a-link}

Cualquiera que tenga el enlace puede abrirlo, sin necesidad de cuenta. Puedes limitarlo:

- **Ver y descargar**, o **Solo subida**: un buzón donde pueden añadir archivos sin ver nada de lo que hay dentro.
- una **fecha de caducidad**,
- una **contraseña**, que envías por otra vía distinta al enlace,
- un **límite de descargas**, o de cuánto se puede subir: eso ocupa espacio en tu almacenamiento,
- los **tipos de archivos** que se pueden subir: fotos y vídeos, música, documentos, solo PDF o extensiones que escribas, como zip y stl.

Si cambias estas opciones más adelante, la dirección sigue siendo la misma. Si desactivas el enlace, deja de funcionar al momento. **Enlaces compartidos**,
en el menú, muestra todos los tuyos, y cuántas veces se abrió cada uno. Tus propias visitas no cuentan, y no se guarda nada de quién
vino.

Cuando llegan archivos por un enlace **Solo subida**, KeptBox te avisa: en la parte superior de la página en la web, en Inicio de la aplicación y en una notificación. **Abrir** te lleva a la carpeta.

Las personas a las que envíes un enlace tienen que poder acceder a tu servidor. Si solo está en tu red de casa o en Tailscale,
no podrán: consulta [Acceder desde fuera](/start/outside).

### Archivos de personas que no conoces {#files-from-people-you-do-not-know}

KeptBox guarda lo que la gente sube y nunca lo ejecuta. Si pides un PDF, también mira dentro del archivo: se rechaza un
archivo comprimido o un programa renombrado a .pdf. Pero no es un antivirus. Abre un archivo de un desconocido con el
mismo cuidado que un adjunto de un correo.

## Con personas de tu servidor {#with-people-on-your-server}

Escribe un nombre y pulsa **Compartir**. Si es un archivo, podrán verlo y descargarlo. En una carpeta también eliges si pueden
**añadir**, **editar** o **eliminar**. Lo encontrarán en **Compartido conmigo**. Lo que eliminen va a tu papelera, no a la suya,
así que puedes recuperarlo. Lo que añadan ocupa espacio en tu almacenamiento, no en el suyo.

En la aplicación, **+** coloca las cosas directamente en una carpeta o un álbum que alguien comparte contigo, también una foto nueva de la cámara: elige adónde va en la parte superior de su menú.

## Álbumes {#albums}

Para compartir fotos sin compartir una carpeta, comparte un [álbum](/use/photos#albums).

## Archivos en la caja fuerte {#files-in-the-vault}

Un enlace a un archivo de la [caja fuerte](/use/vault) lleva la clave en la parte de la dirección que va después de `#`, que los navegadores
no envían al servidor. Quien tenga el enlace completo puede abrir el archivo.
