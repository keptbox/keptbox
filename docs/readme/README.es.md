<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logotipo de KeptBox">

# KeptBox

### Tus archivos, en casa.

Tu propia nube privada para archivos, fotos, música y copias de seguridad del teléfono.<br>
Un pequeño servidor en un equipo que te pertenece, con aplicaciones para la web, Android, Windows, macOS y Linux.<br>
Gratuito y de código abierto.

[![Última versión](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Licencia: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Servidor: Go](https://img.shields.io/badge/server-Go-00add8)
![Aplicaciones: Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![Patrocinar](https://img.shields.io/badge/sponsor-♥-db61a2)](#apoya-a-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · **Español** ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Esta es una traducción; el README en inglés es la referencia.*

**[Documentación](https://keptbox.github.io/keptbox/es/)** ·
[Primeros pasos](#empieza-en-un-minuto) ·
[Funciones](#lo-que-incluye) ·
[Aplicaciones](#aplicaciones) ·
[Seguridad](#seguridad-que-puedes-comprobar) ·
[Hoja de ruta](#lo-que-viene) ·
[Apoyo](#apoya-a-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Archivos y carpetas en la aplicación web">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>de memoria en reposo</td>
    <td align="center"><b>1 programa</b><br>sin base de datos que configurar</td>
    <td align="center"><b>10 idiomas</b><br>y el tuyo es bienvenido</td>
    <td align="center"><b>3,800+ pruebas</b><br>antes de cada cambio</td>
    <td align="center"><b>0</b><br>anuncios, rastreadores ni planes de pago</td>
  </tr>
</table>

## Por qué KeptBox

- 📱 **Tu teléfono hace copias de seguridad solo.** Cámara, WhatsApp y cualquier carpeta que elijas, en segundo plano, en tu propio disco.
- 🖼️ **Cada foto, fácil de encontrar.** Una cronología, las personas que aparecen, un mapa, álbumes, recuerdos y búsqueda por las palabras escritas en una imagen.
- 💻 **Tu ordenador también.** Un programa para Windows, macOS y Linux mantiene las carpetas iguales en los dos lados, o solo hace copia de seguridad de ellas.
- 🗂️ **Tus archivos siguen siendo archivos normales.** Carpetas corrientes en tu disco, accesibles para cualquier programa. Si dejas de usar KeptBox, todo sigue ahí.
- 🪶 **Lo bastante ligero para un equipo antiguo.** Unos 60 MB de memoria en reposo. Una Raspberry Pi 4 o un servidor con 1 GB es más que suficiente.
- ⏪ **¿Borraste algo por error? Vuelve atrás.** Papelera, versiones anteriores y Rewind, que devuelve una carpeta entera al estado de una fecha anterior.
- 🔒 **Privado de verdad.** Passkeys, inicio de sesión en dos pasos y una bóveda cifrada que ni siquiera tu servidor puede leer.
- 👨‍👩‍👧 **Pensado para toda la familia.** Una cuenta y un límite de almacenamiento para cada persona, carpetas y álbumes compartidos, y enlaces con contraseña y fecha de caducidad.
- 🚚 **Mudarse es fácil.** Trae todo desde Nextcloud, ownCloud, Immich, Dropbox, Google Takeout o un NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="La página Fotos de la aplicación web de KeptBox: una cronología de las fotos de una familia por fecha"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Fotos en un mapa"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Mis archivos"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Un enlace compartido con contraseña y fecha de caducidad"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: tus archivos tal como estaban"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="La bóveda, que el servidor no puede leer"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Inicio de la aplicación de Android: espacio libre, últimas fotos y archivos">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Mis archivos en el teléfono">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="La página de copia de seguridad de la aplicación">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Fotos en la aplicación de Android">
</p>

<p align="center"><sub>Biblioteca de una familia ficticia. Las fotos son de Unsplash (ver <a href="#agradecimientos">Agradecimientos</a>).</sub></p>

## Empieza en un minuto

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Abre `http://<tu servidor>:8080` y crea tu cuenta. Eso es todo: tus archivos están en `./data/files/<usuario>/`.

¿Sin Docker, o quieres acceder desde fuera de casa? **[La documentación](https://keptbox.github.io/keptbox/es/)** explica cada opción paso a paso.

## Lo que incluye

| | |
|---|---|
| **Fotos y vídeos** | Una cronología por día, mes y año, las personas que aparecen, un mapa, álbumes, recuerdos de este día en años anteriores, fotos en movimiento, una presentación, girar y recortar. La búsqueda encuentra las palabras escritas en una foto. Las caras y las palabras se leen en tu propio servidor, si lo activas (requiere más memoria). |
| **Limpieza** | Fotos casi iguales, borrosas, capturas de pantalla, archivos idénticos, las más grandes y las más antiguas. Tú eliges qué se va. |
| **Copia del teléfono** | Fotos nuevas, vídeos y cualquier carpeta, en segundo plano, enviados una vez y reanudados tras un corte. Solo Wi-Fi, un límite de datos móviles, carpetas por álbum o fecha. Liberar espacio en el teléfono cuando se ha comparado la copia del servidor. |
| **Archivos** | Subidas de cualquier tamaño que se reanudan, búsqueda por nombre y dentro de documentos, favoritos. PDF, Word, Excel, PowerPoint, vídeo, música, Markdown, archivos comprimidos y modelos 3D se abren directamente en el navegador. |
| **Ordenadores** | Carpetas iguales en Windows, macOS y Linux, o solo copia de seguridad, con iconos de estado en los archivos. En Linux también archivos bajo demanda. WebDAV para todo lo demás. |
| **Música** | Tus canciones por álbum, artista y carpeta, con carátulas, una cola, un temporizador de sueño y canciones guardadas sin conexión en el teléfono. |
| **Compartir** | Enlaces con contraseña, fecha de caducidad y un límite, enlaces a los que otros pueden subir archivos, y carpetas y álbumes compartidos con las personas de tu servidor. |
| **Privado** | Una caja fuerte cifrada, una carpeta bloqueada, claves de acceso, inicio de sesión en dos pasos y una contraseña de aplicación para cada programa. |
| **Deshacer** | Papelera, versiones anteriores y Rebobinar para una carpeta entera. |
| **Funcionamiento** | Una cuenta y un límite de almacenamiento para cada persona, varios discos (también los que ya tienen archivos), una copia de seguridad cada noche a otro disco o cifrada a la nube, actualizaciones firmadas. SQLite integrado, o PostgreSQL si lo prefieres. |

La lista completa, con una página sobre cada cosa: **[todo lo que hace](https://keptbox.github.io/keptbox/start/features)**.

## Aplicaciones

La versión más reciente es la **0.10.10** ([novedades](../releases/0.10.10.md)).

| | |
|---|---|
| **Web** | Todo, en cualquier navegador. Viene incluida con el servidor. |
| **Android** | El APK está en la página de [lanzamientos](https://github.com/keptbox/keptbox/releases/latest) y Obtainium la mantiene actualizada. F-Droid y Google Play llegarán pronto. |
| **Linux** | Mantiene las carpetas igual en tu ordenador, o solo hace copia de seguridad de ellas, con archivos bajo demanda: AppImage, .deb, .rpm y Arch, en la página de [lanzamientos](https://github.com/keptbox/keptbox/releases/latest). [Cómo instalarlo](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | El programa de sincronización y copia de seguridad para Windows 10 o posterior, con iconos de estado en tus archivos: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | El programa de sincronización y copia de seguridad para macOS 13 o posterior, Apple e Intel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone, iPad** | La aplicación web, en el navegador. Una aplicación propia está en desarrollo. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Consíguelo en GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Consíguelo en Obtainium" height="40"></a>
</p>

## Seguridad que puedes comprobar

- **Más de 3,800 pruebas automatizadas** para el servidor, la aplicación web y la aplicación de Android se ejecutan antes de aceptar cada cambio.
- **También se prueban las pruebas.** El código que protege los archivos, las cuentas y los elementos compartidos se rompe a propósito para verificar que alguna prueba lo detecte.
- **Lo atacamos nosotros mismos.** El inicio de sesión, los enlaces compartidos, las subidas y la bóveda tienen pruebas que intentan vulnerarlos, y las
  [revisiones escritas](../../docs/reviews/) detallan qué se encontró y se corrigió.
- **Las actualizaciones están firmadas,** hacen primero una copia de la base de datos y nunca tocan una base de datos de una versión más reciente.
- **No se oculta nada.** El [modelo de amenazas](../../docs/threat-model.md), las [lecciones de brechas ajenas](../../docs/security-lessons.md)
  y el [motivo de cada decisión](../../docs/adr/) están en este repositorio.

Como con cualquier almacenamiento, guarda una segunda copia: KeptBox hace una copia de seguridad cada noche si le das un lugar donde guardarla. ¿Encontraste un fallo? Consulta [SECURITY.md](../../SECURITY.md).

## Ayuda a KeptBox a hablar tu idioma

KeptBox habla inglés, turco, árabe, chino, francés, alemán, japonés, portugués, ruso y español. Ocho de estos idiomas se
tradujeron de forma automática, así que un hablante nativo nota enseguida qué podría sonar mejor. **No hace falta ser programador:**
[aquí se explica cómo corregir una frase o añadir tu idioma](https://keptbox.github.io/keptbox/es/about/translating).

¿Algo no funciona o falta? [Informa de un problema](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) o
[sugiere una idea](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Todos los informes se leen.

## Lo que viene

Archivos bajo demanda en Windows · una aplicación para iOS · F-Droid y Google Play · una auditoría de seguridad externa ·
notas guardadas como archivos normales. En orden, y cómo opinar: [la hoja de ruta](https://keptbox.github.io/keptbox/es/about/roadmap).

## Quién lo hace

Un ingeniero de software sénior, que decide qué es KeptBox y cómo debe sentirse, lo usa a diario en un servidor doméstico real y teléfonos reales. Cada cambio pasa por las mismas pruebas y revisiones, y todas están aquí para leerlas y ejecutarlas.

¿Quieres compilarlo tú mismo? Con Go 1.27+, Node.js 24+ y pnpm, `make build` genera `./bin/kept`. Para modificarlo: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Apoya a KeptBox

KeptBox es gratuito y seguirá siéndolo: sin planes de pago, sin anuncios, sin inversores. Si te resulta útil, puedes ayudar a que continúe:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Invítame a un café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Criptomonedas" height="36"></a>
</p>

Confía únicamente en los métodos de pago indicados en [docs/funding.md](../../docs/funding.md) en este repositorio.

## Licencia

- Código: [GNU AGPL v3](../../LICENSE). Úsalo, modifícalo y alójalo libremente. Si lo distribuyes o lo
  ofreces como servicio en red, publica tus cambios bajo la misma licencia.
- El nombre y el logotipo de KeptBox son marcas registradas, no cubiertas por la licencia del código:
  [TRADEMARK.md](../../TRADEMARK.md).
- Las contribuciones se aceptan bajo el [Acuerdo de Licencia de Colaborador](../../CLA.md).

## Agradecimientos

Las fotos de las capturas de pantalla y del video promocional son obra de fotógrafos en
[Unsplash](https://unsplash.com), servidas por [Lorem Picsum](https://picsum.photos). El autor de cada una
se lista mediante [promo/dataset/photos.py](../../promo/dataset/photos.py) en el archivo `credits.txt` que genera.
Cómo se hizo el video: [promo/README.md](../../promo/README.md).
Gracias a ellos, y gracias a los proyectos de código abierto sobre los que se construye KeptBox: Go, SQLite, PostgreSQL,
Svelte, Flutter y las bibliotecas enumeradas en `go.mod`, `package.json` y `pubspec.yaml`.
