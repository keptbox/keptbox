# Preguntas

### ¿Es gratis? {#is-it-free}

Sí. KeptBox es software libre bajo la licencia AGPL-3.0. Las funciones que la gente necesita nunca costarán dinero, y ninguna función gratuita pasará a ser de pago. Si te resulta útil, puedes [apoyarlo](https://github.com/keptbox/keptbox#support-keptbox).

### ¿En qué dispositivos funciona? {#which-devices-does-it-work-on}

El servidor funciona en Linux. Para usarlo tienes la aplicación web en cualquier navegador, una aplicación de Android y un [programa para Windows, macOS y Linux](/use/computer).

### ¿Funciona en un iPhone? {#does-it-work-on-an-iphone}

Sí, en el navegador: abre la dirección de tu servidor en Safari. Ahí ves tus archivos, fotos, álbumes y música, y puedes compartir y subir. Las fotos nuevas todavía no se envían al servidor solas: para eso hace falta una aplicación, que está en la [hoja de ruta](/about/roadmap). En Android ya funciona hoy.

### ¿Es para fotos o para archivos? {#is-it-for-photos-or-for-files}

Para los dos, en un mismo sitio. Las fotos tienen cronología, las personas que aparecen, un mapa, álbumes, recuerdos, búsqueda por las palabras de una imagen y una limpieza de las fotos que tienes duplicadas. Los archivos tienen carpetas, búsqueda dentro de los documentos, versiones antiguas, uso compartido y WebDAV. [Todo lo que hace](/start/features)

### ¿Puede usar las fotos y los archivos que ya tengo? {#can-it-use-the-photos-and-files-i-already-have}

Sí: [Conectar un disco](/run/disks) o copiar una carpeta en `files/<username>/`; lo que haya dentro aparece tal cual. Desde otro servicio, KeptBox [trae tus archivos](/use/bring-in): desde Immich, con los álbumes, los favoritos y los nombres de las personas.

### ¿Es seguro guardar mis archivos en él? {#is-it-safe-to-keep-my-files-in-it}

Tus archivos siguen siendo archivos normales en tu disco, y se pueden deshacer los borrados, los reemplazos e incluso el de una carpeta entera. Más de 3.800 pruebas automáticas pasan antes de cada cambio, y el código que protege archivos, cuentas y enlaces se ataca a propósito. [Cómo se comprueba](/about/security)

Como con cualquier almacenamiento, guarda una segunda copia. KeptBox hace [una copia de seguridad cada noche](/run/backups) si le das un lugar.

### ¿Puedo seguir usando la carpeta con otros programas? {#can-i-keep-using-the-folder-with-other-programs}

Sí. Cambia los archivos en `files/<username>/` como quieras y KeptBox se adapta. Eso sí, los archivos modificados ahí no guardan versiones antiguas, porque KeptBox solo ve el cambio después de que ocurra.

### ¿Dónde puede funcionar? {#where-can-it-run}

En un servidor Linux con procesador de 64 bits: Ubuntu, Debian, Fedora u otro, en un PC, una Raspberry Pi o un servidor alquilado. En un NAS que ejecute Docker y tenga procesador de 64 bits, la imagen también debería funcionar.

### ¿Funciona sin internet? {#does-it-work-without-the-internet}

Sí, en casa todo funciona en tu propia red. Las imágenes del mapa sí necesitan internet.

### ¿Pueden usarlo varias personas? {#can-several-people-use-it}

Sí. Cada una tiene una [cuenta](/run/people) con sus propios archivos, y puedes [compartir](/use/sharing) carpetas y álbumes.

### ¿Qué pasa cuando el disco se llena? {#what-happens-when-the-disk-is-full}

Las subidas se rechazan antes de que el disco se llene del todo, para que la base de datos siga pudiendo escribir y puedas iniciar sesión y borrar cosas.

### ¿Quién lo hace? {#who-makes-it}

Un ingeniero de software sénior y Claude, una IA, trabajando en equipo. El ingeniero decide qué es KeptBox y cómo debe sentirse, lo usa a diario en un servidor casero real y en teléfonos reales, prueba cada compilación y devuelve todo lo que no está a la altura. KeptBox es el resultado de cientos de esas rondas.

Cada cambio tiene que pasar todas las pruebas, y cada decisión está [documentada con sus motivos](https://github.com/keptbox/keptbox/tree/main/docs/adr), para que puedas juzgar el trabajo por tu cuenta.
