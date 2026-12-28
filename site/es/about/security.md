# Privacidad y seguridad

## Qué sale de tu servidor {#what-leaves-your-server}

Nada sobre ti ni sobre tus archivos llega al proyecto: sin telemetría, sin cuenta, sin anuncios. El propio servidor solo consulta fuera esto:

| Qué | A quién | Cómo desactivarlo |
|---|---|---|
| Si hay una versión nueva, una vez al día | GitHub | *Administración → Servidor → Actualizaciones*, o `KEPT_UPDATE_URL=off` |
| Los programas para caras, vídeos y PDF, una sola vez (no con Docker) | GitHub y PyPI | `KEPT_HELPERS=off` |
| Los modelos de reconocimiento facial, una sola vez | GitHub | `KEPT_FACES=off` |
| Los modelos que leen texto en fotos, una sola vez, solo si lo activas | Hugging Face | Déjalo desactivado: *Administración → Fotos y búsqueda* |
| Copias de seguridad en la nube o traer archivos | El servicio que elijas | No lo configures |

Tu navegador o teléfono descarga las imágenes del [mapa](/use/photos#the-map) desde OpenStreetMap, y las imágenes de satélite desde Esri, después de que tú lo permitas.

## Qué lo protege {#what-protects-it}

- Las contraseñas se guardan como hashes Argon2id y se frena cualquier intento de adivinarlas. Hay [claves de acceso e inicio de sesión en dos pasos](/use/signing-in).
- Si la red de casa no usa HTTPS, la aplicación del teléfono y el programa del ordenador comprueban que quien responde es tu servidor antes de enviar nada. En otra red Wi-Fi, el dispositivo de un desconocido puede tener
  la misma dirección que tu servidor en casa.
- La base de datos se copia antes de cada actualización y, si falta un disco, nunca se interpreta como archivos borrados.
- Las actualizaciones solo se instalan si están firmadas con la clave del proyecto.

## Cómo se comprueba {#how-it-is-checked}

- **Con pruebas, todas antes de cada cambio**: más de 3.800, para el servidor, la aplicación web y la aplicación de Android. El código que protege los archivos y las cuentas se rompe a propósito para comprobar que alguna prueba lo detecta.
- **Atacándolo.** El inicio de sesión, los enlaces, las subidas y la caja fuerte tienen pruebas que intentan romperlos, y [revisiones](https://github.com/keptbox/keptbox/tree/main/docs/reviews) escritas.
- **Usándolo**, cada día, en un servidor doméstico real y en teléfonos reales.
- **Tú mismo.** Todo el código es abierto, y también [las razones que hay detrás de cada decisión](https://github.com/keptbox/keptbox/tree/main/docs/adr).

## Qué depende de ti {#what-is-up-to-you}

- **Los archivos normales no están cifrados en el disco del servidor.** Siguen siendo archivos normales, para que siempre sean tuyos. Si cabe la posibilidad de que te roben el disco, cífralo y guarda los archivos más privados en la [caja fuerte](/use/vault).

El [modelo de amenazas](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md) repasa quién podría atacar un servidor, qué se interpone en su camino y dónde no hay nada que lo detenga.

## Si administras un servidor {#if-you-run-a-server}

1. No lo expongas a internet abierto sin HTTPS. [Tailscale](/start/outside#tailscale-simplest-private) es la forma segura más sencilla.
2. Activa el inicio de sesión en dos pasos para el administrador.
3. Guarda una [copia de seguridad](/run/backups) en otro sitio.
4. [Actualiza](/run/updates) cuando salga una corrección de seguridad. KeptBox las muestra en la parte superior de todas las páginas.

## ¿Has encontrado un fallo? {#found-a-flaw}

Por favor, no abras una incidencia pública. Usa **Report a vulnerability** en la [pestaña Security](https://github.com/keptbox/keptbox/security) del repositorio. En [SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) se explica qué puedes esperar.
