# Preguntas

### ¿Es gratis? {#is-it-free}

Sí. KeptBox es software libre bajo la licencia AGPL-3.0. Las funciones que la gente necesita nunca costarán dinero, y ninguna función gratuita pasará a ser de pago. Si te resulta útil, puedes [apoyarlo](https://github.com/keptbox/keptbox#support-keptbox).

### ¿Hay aplicación para iPhone? ¿Y para el ordenador? {#is-there-an-app-for-iphone-for-my-computer}

Para Windows, macOS y Linux hay un [programa que mantiene las carpetas iguales](/use/computer). En un iPhone, usa la aplicación web en el navegador; hay una aplicación en la [hoja de ruta](/about/roadmap).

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
