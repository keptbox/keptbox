<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logotipo de KeptBox">

# KeptBox

### Tus archivos, en casa.

Un hogar rápido, privado y autoalojado para tus archivos y fotos:<br>
una aplicación web y una aplicación de Android, un pequeño servidor de tu propiedad.

[![Última versión](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Licencia: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Servidor: Go](https://img.shields.io/badge/server-Go-00add8)
![Aplicaciones: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Patrocinar](https://img.shields.io/badge/sponsor-♥-db61a2)](#apoya-a-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · **Español** ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Esta es una traducción; el README en inglés es la referencia.*

**[Documentación](https://keptbox.github.io/keptbox/es/)** ·
[Empezar](#empieza-en-un-minuto) ·
[Funciones](#lo-que-incluye) ·
[Aplicaciones](#aplicaciones) ·
[Seguridad](#seguridad-que-puedes-comprobar) ·
[Hoja de ruta](#lo-que-viene) ·
[Apoyar](#apoya-a-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Archivos y carpetas en la aplicación web">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="Un documento de Word abierto en el navegador"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="Búsqueda por nombre y dentro de los documentos"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="Un enlace compartido con contraseña y fecha de caducidad"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="La caja fuerte, que el servidor no puede leer"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: tus archivos como estaban"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="La página de Fotos de la aplicación web de KeptBox: una línea de tiempo con las fotos de una familia ordenadas por fecha"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="Fotos en un mapa"></td>
    <td><img src="../../docs/assets/music.jpg" alt="Música reproducida en el navegador"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="Personas, discos y copias de seguridad"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Pantalla de inicio de la aplicación de Android: espacio libre, últimas fotos y archivos">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Mis archivos en el teléfono">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="La página de copia de seguridad de la app">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Sección de Fotos de la aplicación de Android">
</p>

<p align="center"><sub>Biblioteca de una familia ficticia. Las fotos son de Unsplash (consulta <a href="#agradecimientos">Agradecimientos</a>).</sub></p>

---

KeptBox guarda tus archivos y fotos en tu propia casa: tus
archivos en tu propio disco, copias de seguridad de las fotos de tu teléfono, compartir en familia y nadie
más de por medio. Sin anuncios, sin telemetría y sin tener que crear una cuenta con nosotros.

Está diseñado para ese pequeño equipo debajo del televisor: **un solo programa, sin servidor de bases de datos, sin Redis, sin cron**. Basta con una
Raspberry Pi 4 o un VPS de 1 GB.

## Por qué KeptBox

| | |
|---|---|
| 🗂️ **Tus archivos siguen siendo archivos normales** | Cada archivo es un archivo corriente en tu disco. Si dejas de usar KeptBox, tus carpetas siguen ahí. Copia archivos con un gestor de archivos, rsync o SMB: aparecerán en cuestión de segundos. |
| ⚡ **Un único programa ligero** | Un solo binario en Go que incluye la aplicación web. Nada más que instalar, actualizar o mantener en ejecución. |
| 🛡️ **Actualizaciones que no pueden dañar tus datos** | Cada nueva versión copia la base de datos antes de modificarla, actualiza desde cualquier versión anterior y se niega a tocar una base de datos de una versión posterior. Probado con carpetas de datos generadas por compilaciones antiguas reales. |
| 🗑️ **Nada se borra en silencio** | Todo va a la papelera, se conservan las versiones anteriores y cualquier carpeta puede volver al estado que tenía en una fecha concreta. Un disco que no esté montado nunca se interpreta como «se ha borrado todo». |
| 🔄 **Sincronización bien hecha** | Identificadores de archivo estables, revisiones y un registro de cambios en el servidor. Se siguen los cambios de nombre, se conservan ambas versiones en caso de conflicto y las subidas interrumpidas se reanudan. |
| 🔒 **Privado por diseño** | Passkeys, inicio de sesión en dos pasos, una bóveda cifrada que el servidor no puede leer y enlaces compartidos con contraseña y fecha de caducidad. |

## Lo que incluye

**Archivos**: carpetas, subidas reanudables de cualquier tamaño, papelera, versiones, volver a una fecha anterior, favoritos,
búsqueda por nombre y dentro de documentos, y vistas previas de imágenes, vídeo, audio, PDF, texto, archivos comprimidos y
archivos de Word, Excel y PowerPoint directamente en el navegador.

**Fotos**: línea de tiempo por fecha, mapa, álbumes compartidos con otras personas y detección y agrupación de las personas que aparecen en tus
fotos, todo en tu propio servidor.

**Copia de seguridad del teléfono**: cámara y cualquier carpeta que elijas (incluido WhatsApp), en segundo plano, manteniendo
los álbumes del teléfono como álbumes.

**Compartir**: enlaces con contraseña y fecha de caducidad, carpetas compartidas con otras cuentas y álbumes.

**Para el administrador familiar**: cuentas con límites de almacenamiento, varios discos (compartidos o uno por persona),
copia de seguridad cifrada en un segundo disco, SQLite o PostgreSQL (que el propio KeptBox puede configurar y ejecutar), WebDAV para cualquier gestor de archivos y rclone,
e importación desde Google Takeout, Dropbox, Immich y otros servidores WebDAV.

**Idiomas**: inglés y turco, además de árabe, chino, francés, alemán, japonés, portugués, ruso y español (traducidos automáticamente). [Ayuda a corregir una traducción](https://keptbox.github.io/keptbox/es/about/translating), o añade la tuya.

## Empieza en un minuto

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Abre `http://<your server>:8080` y crea la cuenta de administrador. Tus archivos se guardarán en
`./data/files/<username>/`.

Desde fuera de casa, con HTTPS: Tailscale (lo más sencillo), Cloudflare Tunnel, Caddy o nginx,
cada uno con una configuración probada. **[La documentación](https://keptbox.github.io/keptbox/es/)** cubre todo esto, todas las funciones, copias de seguridad, actualizaciones y resolución de problemas. [La guía de instalación](../../docs/install.md) también está aquí en una sola página.

## Aplicaciones

| | |
|---|---|
| **Web** | Todo, en cualquier navegador. Viene incluida con el servidor. |
| **Android** | Archivos, fotos, copia de seguridad, archivos sin conexión, la bóveda y uso compartido. El APK está en la página de [Releases](https://github.com/keptbox/keptbox/releases/latest), y Obtainium la mantiene actualizada. Próximamente en Google Play y F-Droid. |
| **Escritorio** *(próximamente)* | Carpetas sincronizadas en ambos sentidos entre tu ordenador y tu servidor. Ahora mismo se está probando una versión preliminar para Linux, con Dolphin indicando en cada archivo si está sincronizado; después llegarán Windows y macOS. Consulta [lo que viene](#lo-que-viene). |
| **iOS** | En desarrollo. |
| **Cualquier otro sistema** | WebDAV: Explorador de Windows, Finder de macOS, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Descárgalo en GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Descárgalo en Obtainium" height="40"></a>
</p>

La aplicación y el servidor te avisan cuando sale una nueva versión y solo confían en las versiones firmadas con la
clave de KeptBox. Actualizar es un solo comando, o un solo botón en Administración, donde KeptBox puede reemplazar su propio programa.

## Seguridad que puedes comprobar

Un servidor de archivos guarda lo más importante para la gente, así que todo lo que respalda las afirmaciones anteriores está en
este repositorio, para que puedas leerlo y ejecutarlo:

- **Más de 2,000 pruebas automatizadas que se ejecutan antes de cada commit.** 889 pruebas en Go para el servidor (toda la batería
  una segunda vez contra PostgreSQL), 269 pruebas de navegador que hacen clic por la aplicación web real y 903 pruebas de la
  aplicación de Android. Un cambio solo entra cuando todas y cada una de ellas pasan.
- **Pruebas que están probadas.** El código que protege archivos, cuentas y elementos compartidos se rompe a propósito,
  una regla cada vez, para demostrar que una prueba falla cuando debe: más de un centenar de comprobaciones de mutación hasta
  ahora, cada una documentada con lo que rompió.
- **Atacado, no solo probado.** El inicio de sesión, los enlaces compartidos, las subidas mediante enlaces, la bóveda y
  todo lo que lee archivos de desconocidos cuentan con pruebas que intentan vulnerarlos, además de revisiones escritas:
  [uso compartido](../../docs/reviews/2026-11-sharing-review.md), [la bóveda](../../docs/reviews/2026-11-vault-review.md) y [todo el código fuente, antes de la primera versión](../../docs/reviews/2026-12-before-release.md).
- **Cada decisión documentada.** 62 [registros de decisiones de arquitectura](../../docs/adr/) explican qué se
  eligió y qué coste tiene.
- **Los errores también están documentados.** [Lecciones de seguridad](../../docs/security-lessons.md) y un
  [modelo de amenazas](../../docs/threat-model.md).
- **Informar de una vulnerabilidad:** consulta [SECURITY.md](../../SECURITY.md).

La versión 0.9 es la primera versión pública, tras un uso diario en un servidor doméstico real. Todavía no se ha hecho una auditoría externa y está
en la lista de abajo. Mantén una copia de seguridad, como con cualquier almacenamiento: KeptBox hace una cada noche si le das un sitio.

**¿Algo no funciona bien o falta?** [Informa de un problema](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) o
[sugiere una idea](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Todos los informes se leen.

## Lo que viene

- **Aplicación de escritorio**: salida de pruebas del cliente de Linux, con archivos bajo demanda (todo lo que hay en el
  servidor visible en tu ordenador, descargado al abrirlo); después Windows y macOS
- **Aplicación de iOS**
- **KeptNotes**: notas guardadas como archivos Markdown normales en tus propias carpetas, para que la
  búsqueda, el uso compartido, las copias de seguridad y la bóveda también funcionen con ellas
- Publicación de la aplicación de Android en **Google Play**
- **Una auditoría de seguridad externa**
- Edición de documentos de oficina en el navegador, como integración opcional

En orden, y cómo dar tu opinión: [la hoja de ruta](https://keptbox.github.io/keptbox/es/about/roadmap).

## Cómo está hecho

KeptBox es trabajo en equipo entre un ingeniero de software y Claude, una IA. El ingeniero decide qué
es KeptBox y qué sensación debe transmitir, lo ejecuta a diario en un servidor doméstico real y en teléfonos reales, prueba cada
compilación y devuelve lo que no está a la altura. Claude escribe la mayor parte del código. Cientos de rondas de eso, no un solo
prompt, lo han traído hasta aquí. Lo que lo hace seguro es el filtro por el que pasa cada cambio, lo haya escrito quien lo haya escrito: toda la batería de pruebas anterior, las
comprobaciones de mutación y un motivo por escrito para cada decisión ([ADRs](../../docs/adr/)). No te fíes solo de nuestra
palabra: las pruebas, las revisiones y los registros de decisiones están todos aquí para leerlos y ejecutarlos.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

Compilar desde el código fuente requiere Go 1.27+, Node.js 24+ y pnpm: `make build` genera `./bin/kept` y
`tools/check.sh` ejecuta todas las comprobaciones. Consulta [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Apoya a KeptBox

KeptBox es gratuito y de código abierto, y seguirá siéndolo: las funciones que la gente necesita nunca serán de pago,
y ninguna función gratuita pasará a ser de pago. Sin anuncios, sin telemetría, sin inversores: se financia
gracias a las personas que lo usan. Si te resulta útil, puedes ayudar a que continúe:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Invítame a un café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Criptomonedas y a qué se destina el dinero: [docs/funding.md](../../docs/funding.md). Confía únicamente en las direcciones que
aparecen en ese archivo de este repositorio.

## Licencia

- Código: [GNU AGPL v3](../../LICENSE). Úsalo, modifícalo y alójalo libremente. Si lo distribuyes o lo
  ofreces como servicio en red, publica tus cambios bajo la misma licencia.
- El nombre y el logotipo de KeptBox son marcas registradas y no están cubiertos por la licencia del código:
  [TRADEMARK.md](../../TRADEMARK.md).
- Las contribuciones se aceptan bajo el [Acuerdo de Licencia de Colaborador](../../CLA.md).

## Agradecimientos

Las fotos de las capturas de pantalla y del vídeo promocional son de fotógrafos de
[Unsplash](https://unsplash.com), servidas mediante [Lorem Picsum](https://picsum.photos). Quién tomó cada una
aparece en el archivo `credits.txt` que genera [promo/dataset/photos.py](../../promo/dataset/photos.py).
Cómo está hecho el vídeo: [promo/README.md](../../promo/README.md).
Gracias a todos ellos y gracias a los proyectos de código abierto sobre los que está construido KeptBox: Go, SQLite, PostgreSQL,
Svelte, Flutter y las bibliotecas enumeradas en `go.mod`, `package.json` y `pubspec.yaml`.
