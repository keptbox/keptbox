# Instalar KeptBox

KeptBox es un solo programa y no necesita otros servicios para funcionar. Una Raspberry Pi 4 o un VPS
de 1 GB son suficientes. Tus archivos se guardan como archivos normales en la carpeta de datos.

- [1. Ponerlo en marcha](#1-start-it): Docker o el binario con systemd
- [2. Primeros pasos](#2-first-steps)
- [3. Acceder desde fuera](#3-reaching-it-from-outside): Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Conectar gestores de archivos y rclone (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Copias de seguridad](#5-backups)
- [6. Actualizar y volver a una versión anterior](#6-updating-and-rolling-back)
- [7. Ajustes](#7-settings)
- [8. Resolución de problemas](#8-troubleshooting)

## 1. Ponerlo en marcha {#_1-start-it}

### Con Docker (recomendado) {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # o: podman compose up -d
```

Abre `http://<this machine>:8080`. Los archivos se guardan en `./data/files/<username>/`.

El servidor se ejecuta como el propietario de `./data`, nunca como root. Si la carpeta es nueva (que
Docker crea como root), en el primer arranque pasa a pertenecer al uid 1000 (`KEPT_UID` y `KEPT_GID`
permiten elegir otro). Si `./data` pertenece a root y ya contiene archivos, se rechaza: asígnasela al
usuario adecuado con `sudo chown -R`.

Con Podman sin root (Fedora y similares), añade dos cosas al servicio `kept`: `:Z` al final del
volumen (`- ./data:/data:Z`), o SELinux impedirá que el contenedor acceda a `./data`; y
`userns_mode: keep-id`, para que el servidor se ejecute con tu usuario y los archivos de `./data` sigan
siendo tuyos en lugar de pertenecer a un número que solo conoce Podman. `podman-compose up -d` lee el
mismo archivo.

compose.yml también monta `/mnt` y `/media` del equipo, donde Linux coloca otros discos: si hay más de
un disco, la primera página de la configuración pregunta en cuál guardar tus archivos, y estos van a una
carpeta `keptbox` dentro de él (`./data` guarda un pequeño archivo que apunta allí). KeptBox necesita
poder escribir ahí: asigna la carpeta del disco al usuario con el que se ejecuta KeptBox (uid 1000, salvo
que `KEPT_UID` indique otro). Con SELinux (Fedora), el contenedor solo ve esos discos con
`security_opt: [label=disable]` en el servicio `kept`; nunca pongas `:Z` en `/mnt`, porque reetiquetaría
todo el disco. Elimina esas dos líneas si quieres mantenerlo todo en `./data`.

<!-- #endregion docker -->

### Sin Docker (systemd) {#without-docker-systemd}

<!-- #region systemd -->

Esto descarga la última [versión](https://github.com/keptbox/keptbox/releases/latest) para tu equipo (un
PC o una Raspberry Pi con sistema de 64 bits), la verifica y la guarda como `kept`:

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Después créalo como servicio, con su propio usuario:

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> La unidad escucha en `127.0.0.1:8080`, pensada para usarse detrás de Tailscale o un proxy inverso. Para
> abrir KeptBox desde otros equipos de tu red, cambia `KEPT_LISTEN` a `:8080`: ejecuta
> `sudo systemctl edit keptbox`, añade las dos líneas siguientes y reinicia el servicio.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

El servicio está aislado: solo puede escribir en `/srv/kept`. Para usar otros discos, consulta
[Discos y el servicio systemd](#disks-and-the-systemd-service).

<!-- #endregion systemd -->

### Qué disco usar {#which-disk}

<!-- #region which-disk -->

KeptBox lo guarda todo en una sola carpeta: tus archivos, sus versiones anteriores y la base de datos.
Por defecto es `./data`, en el disco desde el que se ejecuta el programa. Si ese disco es pequeño o es
una tarjeta de memoria y tienes conectado un disco más grande, pon los datos en el disco grande. Así
también evitas desgastar la tarjeta.

Para mover un servidor ya existente a la carpeta `/mnt/hdd/keptbox`, detenlo y ejecuta, con Docker:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

O con el servicio systemd (la carpeta indicada debe pertenecer al usuario `kept`, y el servicio debe
tener [permiso para escribir ahí](#disks-and-the-systemd-service)):

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

El comando comprueba el espacio disponible, lo copia todo, compara cada byte y solo entonces hace el
cambio. Tu comando de arranque no cambia: `./data` ahora contiene un pequeño archivo que apunta al nuevo
lugar. La copia anterior se conserva hasta que la borres con `kept move --remove-old`. En un servidor
nuevo con varios discos, la primera página de la aplicación web pregunta dónde guardar los datos, salvo
que ya hayas indicado la carpeta con `--data-dir` o `KEPT_DATA_DIR`. `KEPT_ASK_DISK=true` lo pregunta de
todos modos, partiendo de la carpeta indicada: la imagen de Docker lo activa, con `/data` como punto de
partida y los discos que monta compose.yml para elegir.

| Sistema de archivos | ¿Usarlo? | Qué conviene saber |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Sí, la mejor opción | Propietarios, permisos y diario (journal) |
| NTFS | Sí | Útil para un disco compartido con Windows. No tiene propietarios, así que cualquiera que pueda iniciar sesión en el equipo puede leer los archivos. Probado con ambos controladores de Linux, `ntfs3` y `ntfs-3g` |
| exFAT | Solo si no queda otra | Sin propietarios ni diario: un corte de luz o desconectar el disco puede dañarlo |
| FAT32 | No | No admite archivos de más de 4 GB |
| NFS, SMB y otras unidades de red | No | La base de datos no puede fiarse de los bloqueos ahí y podría dañarse |

KeptBox comprueba el propio disco al abrir la base de datos. Si el disco no admite el modo rápido, usa
uno más lento y lo indica en el registro.

**Monta el disco al arrancar.** Añádelo a `/etc/fstab` con `nofail`, usando `UUID=`, para que conserve su
ruta. Si el disco falta, KeptBox no arranca y explica por qué; no crea un servidor vacío en su lugar. Con
el servicio systemd, sigue intentándolo y arranca en cuanto el disco está disponible. Si el disco vuelve
en otra ruta, ejecuta `kept move --found /new/path/keptbox`.

**Si el disco se desconecta mientras el servidor está en marcha**, no se pierde nada. Las aplicaciones y
la página web muestran que el disco no está disponible, no se escribe nada en el disco del sistema y todo
vuelve a funcionar cuando el disco regresa.

**Un SSD para la base de datos y un disco duro para los archivos (opcional).** Si solo tienes un disco o lo guardas todo en uno grande,
omite este paso. Todo seguirá en la carpeta de datos como hasta ahora. Si tienes ambos, indica una carpeta del SSD en `KEPT_FAST_DIR` y reinicia
el servidor. KeptBox mueve allí la base de datos y luego las miniaturas de tus fotos. Tus archivos se quedan donde están.
Así, al consultar listas, buscar o ver fotos, KeptBox usa el SSD y el disco duro puede seguir en reposo hasta que alguien abra un archivo.

Con Docker, en `compose.yml`:

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

Con el servicio systemd, crea la carpeta y asígnasela al usuario con `sudo install -d -o kept -g kept /ssd/keptbox`. Luego ejecuta
`sudo systemctl edit keptbox` y añade:

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

Las miniaturas ocupan alrededor de medio megabyte por foto, unos 5 GB por cada 10 000 fotos. Las copias diarias de la base de datos se guardan
junto a tus archivos. Así, si falla un disco, no pierdes a la vez la base de datos y sus copias.

- Las dos carpetas van juntas. Para hacer una copia a mano, detén el servidor y copia ambas. Si vas a ejecutar la copia a la vez que el original,
  indica en `KEPT_FAST_DIR` la copia de la carpeta del disco rápido. KeptBox no arranca la copia con la base de datos del original.
- Si quitas el ajuste, la base de datos se queda donde está. Con `KEPT_FAST_DIR=off` vuelve a la carpeta de datos.
  Si indicas otra carpeta, KeptBox la mueve allí.
- Si falta la carpeta, KeptBox no arranca y te explica por qué. No empieza con una base de datos vacía.
- Antes de volver a una versión que aún no tenía este ajuste, arranca KeptBox una vez con `KEPT_FAST_DIR=off`.
- Si pierdes el SSD, tus archivos y las copias diarias de la base de datos siguen en el otro disco. Detén KeptBox, borra el archivo
  `.kept/fast` de la carpeta de datos, copia el archivo más reciente de `.kept/backups` a `.kept/db.sqlite` y vuelve a arrancar
  con `KEPT_FAST_DIR` apuntando a una carpeta del nuevo SSD o sin ese ajuste. Las cuentas, los elementos compartidos y los ajustes quedan como estaban ese día.
  Si usas el PostgreSQL que configura KeptBox, borra también `.kept/database` y crea el archivo a partir de la copia con
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`. Puedes volver a elegir PostgreSQL en la página de Administración.

**Varios discos como uno solo.** KeptBox usa una sola carpeta, así que deja que Linux una los discos:
LVM, btrfs o ZFS. En espejo, puede fallar un disco sin perder nada, a costa de la mitad del espacio.
Sin espejo, si falla un disco, puedes perderlo todo. Un espejo no es una copia de seguridad. Tanto `mergerfs` como las carpetas
compartidas de Unraid (`/mnt/user`) van bien para los archivos, pero no para la base de datos. Si guardas ahí tus datos,
usa `KEPT_FAST_DIR` para poner la base de datos en la caché o en un SSD.

<!-- #endregion which-disk -->

## 2. Primeros pasos {#_2-first-steps}

<!-- #region first-steps -->

1. Abre la dirección. La primera visita te pide **crear la cuenta de administrador** y luego elegir cómo encontrar rostros en las fotos (la opción adecuada para la memoria del servidor ya viene elegida).
2. Añade a las personas que deban tener acceso en *Ajustes → Cuenta → Administración → Personas → Añadir persona*,
   con un límite de almacenamiento si quieres. Nadie puede registrarse por su cuenta.
3. Opcional: añade una **clave de acceso** (*Ajustes → Cuenta → Claves de acceso*) para iniciar sesión
   con tu huella o tu teléfono. Necesita HTTPS con un nombre de dominio: consulta
   [Acceder desde fuera](#3-reaching-it-from-outside).

Los archivos que copies en `data/files/<username>/` por otros medios (un gestor de archivos, rsync, SMB)
aparecen en cuestión de segundos, y también lo que se ponga en un disco añadido. Si la propia carpeta es
una carpeta de red (NFS, SMB), KeptBox busca cambios cada 15 minutos.

<!-- #endregion first-steps -->

## 3. Acceder desde fuera {#_3-reaching-it-from-outside}

<!-- #region outside -->

En tu red de casa, `http://192.168.x.x:8080` sin cifrar sirve para todo excepto:

- **claves de acceso**: los navegadores solo las permiten con un nombre de dominio por HTTPS (o en `localhost`);
- **WebDAV desde el Explorador de archivos de Windows**: Windows solo envía contraseñas por HTTPS.

Elige una de estas opciones para acceder desde fuera de casa y usar HTTPS:

> [!NOTE]
> Una vez que un navegador ha accedido a KeptBox por HTTPS, KeptBox le indica (HSTS, durante un año)
> que no vuelva a usar `http://` sin cifrar para ese nombre de host. Volver a usar ese mismo nombre
> por HTTP plano más adelante no funcionará en esos navegadores; usa otro nombre (o la dirección IP)
> para HTTP plano. Otros nombres de tu dominio no se ven afectados.

> [!WARNING]
> Todas las opciones siguientes activan `KEPT_TRUST_PROXY=true`: así KeptBox confía en lo que dice el proxy
> sobre de dónde viene una petición. No dejes que nada salvo el proxy llegue hasta él:
> `ports: ["127.0.0.1:8080:8080"]` en `compose.yml`, o `KEPT_LISTEN=127.0.0.1:8080` sin Docker. Si queda
> abierto, cualquiera en la misma red podría escribir ese encabezado por su cuenta y saltarse la espera tras
> contraseñas incorrectas.
> Si tu teléfono también usa la dirección de casa directamente, el puerto tiene que seguir abierto en tu red:
> entonces todo depende de quién esté en esa red.

### Tailscale (la más sencilla, privada) {#tailscale-simplest-private}

Solo tus propios dispositivos pueden acceder y no hay que abrir puertos. En la consola de administración
de Tailscale, activa MagicDNS y los certificados HTTPS, y después ejecuta en el servidor:

```sh
tailscale serve --bg 8080
```

KeptBox queda disponible en `https://<machine>.<tailnet>.ts.net` desde tus dispositivos, en el puerto
HTTPS normal: sin `:8080` en la dirección y sin usar la IP de Tailscale. (Con un puerto llegas al HTTP
plano de KeptBox y los navegadores muestran `ERR_SSL_PROTOCOL_ERROR`). `tailscale serve status` muestra
qué se está sirviendo. Configura:

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (pública, sin abrir puertos) {#cloudflare-tunnel-public-no-open-ports}

Crea un túnel hacia `http://localhost:8080` con `cloudflared` y asígnale un nombre de host. Configura
`KEPT_TRUST_PROXY=true` y `KEPT_PUBLIC_URL=https://your.hostname`.

> [!NOTE]
> En el plan gratuito de Cloudflare, una sola petición puede ocupar como máximo 100 MB. Las subidas desde
> la aplicación web no se ven afectadas: se envían en partes de 32 MB. Una subida por WebDAV de más de
> 100 MB fallará a través del túnel. Para esos casos usa la aplicación web o Tailscale.

### Tu propio dominio con Caddy {#your-own-domain-with-caddy}

Caddy obtiene y renueva el certificado por sí solo. Apunta el DNS de tu dominio al servidor y abre los
puertos 80 y 443. Después usa [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile):

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Configura `KEPT_TRUST_PROXY=true` y `KEPT_PUBLIC_URL=https://kept.example.com`.

### Tu propio dominio con nginx {#your-own-domain-with-nginx}

Usa [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf). Los valores por defecto de nginx no son
adecuados para un servidor de archivos, y estas líneas de ese archivo son importantes:

| Ajuste | Por qué |
|---|---|
| `client_max_body_size 0` | El valor por defecto (1 MB) rechaza casi cualquier subida |
| `proxy_request_buffering off` | Las subidas pasan directamente en lugar de guardarse primero en el proxy |
| `proxy_buffering off` | Las actualizaciones en tiempo real y las descargas se transmiten al vuelo |
| `proxy_read_timeout 1h` | Subidas largas y conexiones inactivas de actualizaciones en tiempo real |
| `proxy_set_header Host $host` | Las claves de acceso y los enlaces necesitan el nombre de host real |
| `proxy_set_header X-Forwarded-Proto $scheme` | Las cookies seguras y las claves de acceso necesitan saber que es HTTPS |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox necesita saber quién pregunta: para frenar los intentos de adivinar y distinguir un teléfono en casa de uno que está lejos |

Configura `KEPT_TRUST_PROXY=true` y `KEPT_PUBLIC_URL=https://kept.example.com`.

Ambas configuraciones se han probado delante de un servidor en marcha: subidas de 200 MB (web y WebDAV),
actualizaciones en tiempo real, cookies seguras, claves de acceso y direcciones de cliente correctas ante
un `X-Forwarded-For` falsificado.

<!-- #endregion outside -->

## 4. Conectar gestores de archivos y rclone (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

En *Ajustes → Archivos → Contraseñas de aplicación (WebDAV)*, crea una contraseña para cada dispositivo.
Obtendrás la dirección del servidor (`https://…/dav/`), tu nombre de usuario y la contraseña. La
contraseña de tu cuenta no sirve para WebDAV.

- **Windows:** Explorador de archivos → Este equipo → Conectar a unidad de red → "Conectarse a un sitio web…".
  Solo HTTPS.
- **macOS:** Finder → Ir → Conectarse al servidor (⌘K).
- **Linux:** Dolphin: `webdavs://host/dav/`; Nautilus, *Otras ubicaciones*: `davs://host/dav/`.
- **rclone:** `rclone config` → WebDAV → proveedor **`owncloud`**. Con este proveedor se conservan las
  fechas de los archivos y se detectan bien los cambios. Con "other", rclone solo compara tamaños.

Al eliminar por WebDAV, los archivos van a la papelera, así que cualquier error de un cliente se puede
deshacer.

<!-- #endregion webdav -->

## 5. Copias de seguridad {#_5-backups}

<!-- #region backups -->

Haz copia de seguridad de toda la carpeta de datos. Contiene tus archivos (`files/`) y el estado de
KeptBox (`.kept/`: la base de datos, las versiones antiguas y la papelera).

1. Haz una copia coherente de la base de datos, segura mientras KeptBox está en marcha:
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   Muestra la ruta de la copia (en `.kept/backups/`).
2. Luego copia la carpeta de datos con cualquier herramienta de copia de seguridad, por ejemplo restic:
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Los archivos son archivos normales, así que también puedes restaurarlos por separado con cualquier
herramienta. Para restaurarlo todo: detén KeptBox, vuelve a colocar la carpeta de datos y sustituye
`.kept/db.sqlite` por la copia del paso 1 (si usas `KEPT_FAST_DIR`, borra también `.kept/fast`). En PostgreSQL la copia es un archivo `.keptdump.gz`: cárgala
en una base de datos vacía con `kept database copy --from <copy> --to postgres://…`.

<!-- #endregion backups -->

### Copias de seguridad desde la aplicación web {#backups-from-the-web-app}

<!-- #region backups-web -->

Un administrador añade los destinos en *Administración → Almacenamiento y copia de seguridad*: otro disco en este servidor o
cualquiera de los cerca de 70 servicios en la nube de [rclone](https://rclone.org). Después cada persona
activa su propia copia en *Ajustes → Archivos → Copia de seguridad* y elige el lugar. Las copias se hacen
cada noche a la hora que elija el administrador (las 03:00 por defecto, en la hora del servidor) y solo
envían lo nuevo o lo que ha cambiado. La ventana de Copia de seguridad muestra cuánto espacio tiene cada
lugar y cómo va la copia.

**En un disco**, la copia son archivos normales que se pueden abrir sin KeptBox; los archivos eliminados
y modificados se conservan 30 días. Cifrarla es opcional. **En la nube**, siempre va cifrada, con una
frase de contraseña que solo conoces tú.

**Otras nubes.** Ejecuta `rclone config` una vez en el servidor, con el usuario con el que se ejecuta
KeptBox. El servicio aparecerá en Administración → Almacenamiento y copia de seguridad → Un servicio en la nube. rclone se comunica
directamente con el servicio, así que no hace falta montarlo como disco. Si el servidor no tiene navegador, responde `n` cuando rclone
te pregunte si puedes usar uno. Te indicará qué comando ejecutar en un equipo que sí lo tenga.

**Con Docker**, la imagen ya incluye rclone. Ejecuta este comando en la carpeta donde está `compose.yml`:

```sh
docker compose exec kept rclone config
```

Si arrancaste KeptBox de otra forma (CasaOS, Umbrel, `docker run`), usa `docker exec -it <container> rclone config`. Los
ajustes y los datos de acceso al servicio se guardan en `.kept/rclone`, dentro de la carpeta de datos. Así se conservan
aunque cambies de imagen o ejecutes `kept move`.

Si ya tienes rclone configurado y quieres usar esos ajustes, monta la **carpeta** entera en vez de montar solo
`rclone.conf` e indica dónde está el archivo:

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

El usuario con el que se ejecuta KeptBox (uid 1000 salvo que `KEPT_UID` indique otro) debe poder escribir en esa carpeta.
Cada vez que renueva el acceso al servicio, rclone sustituye el archivo por uno nuevo. Si montas el archivo por separado,
rclone no puede sustituirlo y las copias de seguridad dejarán de hacerse cuando caduque el acceso.

**Recuperar archivos.** En la ventana de Copia de seguridad elige Recuperar y una fecha. Los archivos
vuelven en una carpeta nueva dentro de Mis archivos, sin tocar nada de lo que ya tienes ahí. En un
servidor nuevo o tras reinstalar: añade el mismo lugar, abre la ventana de Copia de seguridad, elige
Recuperar una copia anterior y escribe la frase de contraseña. Una copia en la nube solo se puede abrir
con su frase de contraseña: guárdala en un sitio distinto de este servidor.
Una copia normal en disco no la necesita. Tras reinstalar KeptBox, encontrarás los archivos en la carpeta `<your username>/files` del disco
y podrás volver a copiarlos a mano. KeptBox deja esa carpeta intacta y guarda la copia de la cuenta nueva junto a ella.

Una copia de seguridad de tus archivos no incluye cuentas, elementos compartidos, papelera ni versiones
antiguas. Para eso, guarda también una copia de la base de datos (`kept backup`).

<!-- #endregion backups-web -->

## 6. Actualizar y volver a una versión anterior {#_6-updating-and-rolling-back}

<!-- #region updating -->

KeptBox consulta en GitHub una vez al día si hay una versión más nueva, salvo que lo hayas desactivado en
la configuración inicial o en la página de Administración (o arranques con `KEPT_UPDATE_URL=off`). No se
envía nada sobre tu servidor: GitHub solo ve que algún servidor ha preguntado y desde qué dirección. Un
administrador ve la versión nueva como una línea discreta junto a la versión al pie de la barra lateral,
y en *Administración → Servidor → Actualizaciones*. Solo una corrección de un fallo de seguridad se muestra como una
franja en la parte superior de todas las páginas. Solo se acepta una versión firmada con la clave
integrada en KeptBox.

Con Docker se actualiza la imagen, desde donde esté `compose.yml`:

```sh
docker compose pull && docker compose up -d
```

Sin Docker, cuando el usuario con el que se ejecuta KeptBox tiene permiso para reemplazar el programa,
**Actualizar ahora** en la página de Administración la instala tras pedirte la contraseña y reinicia
KeptBox automáticamente. Con la unidad systemd anterior no puede hacerlo, a propósito: el programa
pertenece a root y el servicio solo puede escribir sus datos. En ese caso, la página muestra el comando:

```sh
sudo kept update --check    # solo indica si hay una versión más nueva
sudo kept update
sudo systemctl restart keptbox
```

Una actualización puede saltar cualquier número de versiones. Antes de modificar la base de datos, KeptBox
guarda una copia en `.kept/backups/db-v<old version>-<time>.sqlite`. Una base de datos escrita por una
versión más nueva nunca la abre una versión anterior: el servidor se niega a arrancar.

Para volver atrás con Docker: detén KeptBox, copia esa copia de seguridad sobre `.kept/db.sqlite` y
arranca la imagen anterior.

`kept update` solo instala una versión más nueva. La compilación nueva se prueba antes de sustituir la
anterior, y la antigua se conserva a su lado. El comando no reinicia el servidor por ti. `--from` indica
otro manifiesto, incluso un archivo local, para servidores sin internet.

Para volver atrás sin Docker, detén primero el servidor:

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # lo que restauró root vuelve a pertenecer al servicio
sudo systemctl start keptbox
```

Si la nueva versión actualizó la base de datos, esto se detiene y te explica por qué. Añade
`--restore-database` para restaurar la copia hecha antes de actualizar: las cuentas, los elementos
compartidos y los ajustes cambiados desde entonces también vuelven atrás. Las sesiones que cerraste en tus dispositivos siguen cerradas,
los enlaces y las contraseñas de aplicación que eliminaste siguen sin funcionar y las personas que quitaste de una carpeta siguen sin acceso.
Se mantienen las contraseñas actuales. Las fotos que pasaste a la carpeta bloqueada vuelven a su sitio anterior, así que vuelve a ponerlas en la carpeta bloqueada.
Los archivos añadidos desde entonces siguen en el disco y el siguiente escaneo los detecta. La base de datos actual se guarda al lado como `.before-rollback-<time>`.

Si restauras a mano una copia de la base de datos, todo queda como el día de la copia, con los dispositivos, enlaces y
contraseñas de entonces. Revísalos cuando arranque el servidor.

No pueden ejecutarse dos servidores sobre la misma carpeta de datos: el segundo se niega a arrancar.

<!-- #endregion updating -->

## 7. Ajustes {#_7-settings}

<!-- #region settings -->

Todos los ajustes tienen valores por defecto que funcionan. Configúralos como variables de entorno (o
consulta `kept serve -h` para las opciones de línea de comandos).

Un interruptor acepta `on` y `off`, o `true`, `false`, `yes`, `no`, `1` y `0`. El servidor indica al arrancar qué ajuste no pudo
leer y qué valor usa en su lugar. Solo los dos que deciden cuándo se elimina algo, `KEPT_TRASH_DAYS` y `KEPT_VERSION_DAYS`, impiden
el arranque hasta que sean un número.

| Variable | Por defecto | Significado |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (`/data` en Docker) | Dónde se guardan los archivos y el estado |
| `KEPT_FAST_DIR` | — | Carpeta en un disco rápido (SSD) para la base de datos y las miniaturas. Los archivos siguen en la carpeta de datos. Con `off`, la base de datos y las miniaturas vuelven a esa carpeta (ver [Qué disco usar](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Dirección y puerto |
| `KEPT_TRUST_PROXY` | `false` | Confiar en `X-Forwarded-*` de un proxy inverso |
| `KEPT_PUBLIC_URL` | — | Dirección externa, p. ej. `https://kept.example.com`: se trata como HTTPS para cookies y claves de acceso |
| `KEPT_SCAN_INTERVAL` | `auto` | Revisarlo todo en busca de cambios hechos fuera de KeptBox. `auto`: una vez al día, y cada 15 minutos solo lo que no se puede vigilar. Esto incluye las carpetas de red y, mientras alguien usa KeptBox, las agrupaciones de discos. O un tiempo, como `12h` (`0` = nunca) |
| `KEPT_WATCH` | `true` | Detectar en segundos los cambios en la carpeta de datos y en los discos añadidos |
| `KEPT_PREVIEW_WORKERS` | hasta 4, tantas como CPU haya; con menos de 4 GB de memoria, la mitad de las CPU, de 2 a 4 | Miniaturas y listados de archivos comprimidos a la vez |
| `KEPT_VERSION_DAYS` | `90` | Días que se conservan las versiones antiguas de los archivos (las 3 más recientes siempre se guardan; `0` = para siempre) |
| `KEPT_TRASH_DAYS` | `30` | Eliminar los elementos de la papelera pasado este número de días (`0` = nunca) |
| `KEPT_DISKS` | — | Otras carpetas del servidor, visibles en solo lectura para una cuenta, p. ej. `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (ver [Otros discos](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Dónde se pueden elegir discos y carpetas de copia de seguridad en la aplicación web |
| `KEPT_BACKUP_TARGETS` | — | Dónde pueden enviar copias de seguridad cifradas los usuarios, p. ej. `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (ver [Copia de seguridad](#backup)) |
| `KEPT_UPDATE_URL` | el manifiesto de versiones en GitHub | Dónde se consulta una vez al día la última versión. `off`: nunca. Los administradores también pueden desactivarlo en la aplicación web |
| `KEPT_DROPBOX_APP_KEY` | — | Clave de una aplicación de Dropbox para traer archivos desde Dropbox (Ajustes, Traer archivos). Solo la clave: el inicio de sesión usa PKCE y la persona pega el código que muestra Dropbox, así que no se configura ningún secreto ni dirección de redirección (ADR 0037). Registra una aplicación con permisos `files.content.read` y `files.metadata.read` |
| `KEPT_FACES` | activado si están Python y OpenCV | `off` desactiva la detección de caras en fotos |
| `KEPT_DATABASE` | — | Vacío: SQLite en la carpeta de datos. O `postgres://user:password@host/name` (ver [PostgreSQL](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | activado (Linux, x86-64) | `off`: no descarga su propio ffmpeg, Python ni OpenCV (ver [Caras](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | el descargado; si no, `python3` | El Python usado para detectar caras |
| `KEPT_FRAMES` | activado si están ffmpeg/pdftoppm | `off` desactiva las imágenes de vídeos y PDF |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` o `json` |

<!-- #endregion settings -->

### PostgreSQL en lugar de SQLite {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

SQLite, la opción por defecto, no necesita nada y basta para una familia o una oficina pequeña. PostgreSQL
es para muchas personas a la vez, o cuando ya lo tienes en funcionamiento.

**KeptBox lo configura.** Si PostgreSQL está instalado, elige PostgreSQL en la configuración inicial (o
más tarde en la página de Administración) y deja marcada "KeptBox lo configura": no hay que escribir nada.
KeptBox crea la base de datos en `.kept/postgres` dentro de la carpeta de datos, la arranca y la detiene
consigo mismo, y se conecta a ella solo mediante un socket en una carpeta que ningún otro usuario puede
abrir; nada escucha en la red. Se copia cada día junto con el resto de las copias de la base de datos en
`.kept/backups/`. La imagen de Docker incluye PostgreSQL 17; en otro equipo instálalo con el paquete del
sistema (`sudo apt install postgresql` en Debian y Ubuntu, `sudo dnf install postgresql-server` en Fedora)
y pulsa "Volver a buscar". KeptBox no se ejecuta como root y PostgreSQL tampoco: ejecuta KeptBox con un
usuario propio (la unidad systemd y la imagen ya lo hacen). Sus mensajes van a `.kept/postgres.log`.

La base de datos se mantiene en la versión principal de PostgreSQL con la que se creó: un sistema que
traiga una más nueva conserva la anterior al lado (Debian y Ubuntu lo hacen), o KeptBox indica al arrancar
qué versión necesita. `KEPT_POSTGRES_BIN` señala la carpeta con los programas de PostgreSQL si están en
una ruta poco habitual. Para copiar la carpeta de datos a otro equipo, detén primero el servidor: una
carpeta de base de datos copiada mientras está en marcha no es una copia de seguridad (las copias diarias
en `.kept/backups/` sí lo son).

**Uno que ya está en marcha.** Si ya tienes PostgreSQL funcionando y con copias de seguridad, o prefieres
que la base de datos esté en otro equipo, crea una base de datos vacía propia para KeptBox (el asistente
rellena el servidor automáticamente si hay uno respondiendo en este equipo):

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Luego elígela en la aplicación web: el asistente pregunta antes de la primera cuenta, explicando para qué
conviene cada opción; KeptBox prueba la dirección y la guarda en `.kept/database` (legible solo por su
propio usuario). O indícala al arrancar el servidor, lo que tiene prioridad y evita que vuelva a preguntar:

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

Los archivos siguen en la carpeta de datos; solo las cuentas, los elementos compartidos y los ajustes van
a PostgreSQL. La carpeta de datos y su base de datos quedan vinculadas en el primer arranque: la base de
datos de otra carpeta, o una vacía donde ya había una, detiene el arranque con un mensaje (`--new-data`
las vuelve a vincular).

Para pasar de una a otra más adelante: en la página de Administración, en Servidor → Base de datos, con tu contraseña.
El servidor se reinicia, lo copia todo sin atender peticiones, comprueba todas las tablas y solo entonces
empieza a trabajar con la copia; la base de datos que deja atrás no se toca (el archivo de SQLite pasa a
`.kept/backups/`). Si falla, se mantiene la base de datos en uso y la página de Administración explica por
qué. Si tienes `KEPT_DATABASE` configurada, cámbiala ahí; o, con el servidor detenido (el origen no se
toca y se comprueban todas las tablas):

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite a PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL a SQLite
```

Luego arranca con (o sin) `KEPT_DATABASE`; para SQLite, coloca el archivo nuevo en `.kept/db.sqlite`. La
búsqueda dentro de los archivos se vuelve a leer de los archivos en el siguiente arranque. Las copias de
seguridad antes de una actualización, la copia diaria y `kept backup` generan archivos `.keptdump.gz` en
PostgreSQL, escritos por el propio KeptBox (no hace falta `pg_dump`).

<!-- #endregion postgres -->

### Caras e imágenes de vídeos y PDF {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

No hay que instalar nada. En Linux x86-64, KeptBox descarga lo que necesita una sola vez, en el primer
arranque, dentro de su carpeta de datos (`.kept/helpers`, unos 185 MB): su propio Python con OpenCV y
PDFium, y ffmpeg. Cada archivo se comprueba con un SHA-256 incluido en KeptBox (ADR 0041). Mientras tanto,
y si no hay red, todo lo demás funciona con normalidad y lo vuelve a intentar cada hora. La imagen de
Docker ya los trae incluidos.

En una Raspberry Pi (arm64) sin Docker no descarga nada: instala los paquetes del sistema y reinicia
KeptBox: `sudo apt install ffmpeg poppler-utils python3-opencv`.

La configuración pregunta cómo encontrar rostros, y la página de Administración tiene la misma opción en *Fotos y búsqueda*, igual que la aplicación de Android en Administración: *Desactivado*, *Ligero (SFace)*, libre para cualquier uso, con alrededor de 0,5 GB de memoria mientras se leen fotos nuevas, o *Más preciso (ArcFace)*, que distingue mejor a las personas, usa unos 1,2 GB y descarga 174 MB más, y sus pesos son solo para uso no comercial. La opción adecuada para la memoria del servidor ya viene elegida: desactivado por debajo de 3 GB, Ligero por debajo de 8 GB y ArcFace a partir de 8 GB. La memoria se libera 5 minutos después de la última foto nueva.

Con `KEPT_HELPERS=off` no descarga nada; entonces se usa lo que tenga el sistema (`ffmpeg`, `pdftoppm`,
`python3` con OpenCV 4.8 o superior para el detector de caras más preciso, 4.10 o superior para el texto), y `KEPT_FACES_PYTHON` permite
indicar otro Python.

### Texto en fotos {#text-in-photos}

Desactivado hasta que lo actives: *Administración → Fotos y búsqueda*. KeptBox lee entonces lo que está escrito en las fotos, como recibos, carteles y
capturas de pantalla, para que la búsqueda los encuentre. Se lee en tu servidor, con el mismo Python y OpenCV que las caras; `KEPT_FACES=off` deja
fuera ambos.

- Descarga 13 MB una sola vez, de Hugging Face, comprobado con un SHA-256 incluido en KeptBox.
- Usa de 0,4 a 0,7 GB de memoria mientras lee, no a la vez que las caras, y la devuelve después.
- Una foto tarda alrededor de un segundo en cuatro procesadores, más cuando está llena de texto: una biblioteca grande tarda horas, o días en un equipo pequeño. Quien use
  el servidor mientras tanto va primero. Las fotos nuevas se leen según van llegando.
- Solo idiomas escritos con letras latinas. La caja fuerte y la carpeta bloqueada nunca se leen.
- Si lo vuelves a desactivar, no se lee nada más; lo que ya se leyó se sigue encontrando.

<!-- #endregion faces -->

### Otros discos {#other-disks}

<!-- #region disks -->

La forma más sencilla es desde la aplicación web: *Administración → Almacenamiento y copia de seguridad → Conectar un disco*. Eliges
una carpeta dentro de `/mnt`, `/media`, `/run/media` o `/srv` (puedes indicar otras con `KEPT_DISK_ROOTS`,
separadas por `:`), cómo se muestra (una carpeta compartida con los archivos del disco tal cual, o una
carpeta para cada persona), quién puede acceder y si solo lee o también escribe, y un límite para quienes
escriben. Un disco así guarda una carpeta `.keptbox` en su raíz cuando se escribe en él: las subidas en
curso y su propia papelera. Sus archivos no entran en la copia de seguridad nocturna. Consulta
[ADR 0044](adr/0044-disks-of-their-own.md). Los lugares de copia se eligen de la misma manera.

El disco principal también está en la lista: la carpeta personal (`~`) del usuario con el que funciona KeptBox, sin las carpetas ocultas. Ahí mismo puedes crear una carpeta nueva.

También se puede conectar entero el disco en el que están los datos del propio KeptBox, con todo lo que ya tiene. La carpeta que contiene los datos queda fuera: no se muestra, y no se puede crear, renombrar ni borrar nada en su lugar. Un lugar de copia de seguridad sigue sin poder contener la carpeta de datos, y ningún disco puede estar dentro de ella.

#### Un servidor WebDAV o una nube como disco {#a-webdav-server-or-a-cloud-as-a-disk}

Un disco es una carpeta en el servidor. Un servidor WebDAV, otro KeptBox o una de las nubes que conoce [rclone](https://rclone.org) se convierte en uno cuando rclone lo monta ahí. Una vez, con el remoto añadido mediante `rclone config`, como el usuario con el que se ejecuta KeptBox:

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Después conecta `/mnt/remote` en *Administración → Almacenamiento y copia de seguridad*. Mientras el montaje no está, la carpeta está vacía: el disco aparece como no conectado y nada de lo que contiene cuenta como borrado. Los cambios hechos al otro lado se ven en 15 minutos, no en segundos, y las carpetas grandes se listan más despacio que en un disco del servidor. Para montarlo en cada arranque, ejecuta el mismo `rclone mount` sin `--daemon` desde un servicio systemd que arranque antes que KeptBox.

#### Discos y el servicio systemd {#disks-and-the-systemd-service}

El servicio solo puede escribir en `/srv/kept`. Autoriza cada disco adicional en el que deba escribir, ya
sea para los datos, para un disco conectado o para copias de seguridad: ejecuta `sudo systemctl edit keptbox`,
añade estas líneas con la carpeta de tu disco y reinícialo.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Discos desde los ajustes {#disks-from-the-settings}

`KEPT_DISKS` muestra una carpeta que está en otro sitio, como `/mnt/hdd/Photos`, como una carpeta de
primer nivel de una cuenta. Puedes navegar por ella, ver vistas previas, descargarla y compartirla, y no
cuenta para la cuota. **Un disco configurado ahí es de solo lectura:** KeptBox nunca modifica nada en él,
así que se impide subir, renombrar, mover o eliminar archivos ahí dentro. Los cambios que hagan allí
otros programas aparecen en segundos. El primer escaneo lee todos los archivos para
calcular su hash, lo que puede llevar horas en un disco grande; el disco se puede usar mientras tanto. Si
el disco no está montado, su carpeta sigue apareciendo en la lista y sus archivos simplemente no se pueden
abrir hasta que vuelva a estar disponible. Consulta [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Copia de seguridad {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` ofrece a los usuarios un lugar para sus copias de seguridad, en
*Ajustes → Archivos → Copia de seguridad*: una carpeta en otro disco o una nube mediante
[rclone](https://rclone.org). En un disco, la copia es una copia normal de archivos corrientes en
`<target>/<username>/files/`, conservando los archivos eliminados y modificados durante 30 días en
`.deleted/`; cifrarla es opcional. En la nube siempre va cifrada.

Para una nube, instala rclone en el servidor (la imagen de Docker ya lo incluye). Ejecuta `rclone config` una vez para añadir un remoto
(aquí llamado `mycloud`) con el usuario con el que se ejecuta KeptBox (con Docker, `docker compose exec kept rclone config`) y después configura
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`.

Para restaurar una copia de seguridad cifrada, incluso en un equipo nuevo, solo con el destino y la frase
de contraseña:

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Si en el destino de la copia faltan archivos o hay algunos dañados, se restauran todos los demás. Junto a ellos encontrarás `Not brought back.txt`,
con la lista de los que no se pudieron recuperar. Para evitarlo, cada vez que hace una copia, KeptBox lee
algunos archivos del destino y vuelve a enviar los que faltan o están dañados. Cuando eso ocurre, te avisa en la ventana de Copia de seguridad.

Si el destino no admite un archivo, KeptBox lo omite y muestra su nombre en la ventana de Copia de seguridad. Puede pasar con un archivo de más de 4 GB en un disco FAT32 o, en una copia normal,
con un nombre que lleve signos como `:` o `?` en un disco formateado para Windows (exFAT, FAT32). Una copia cifrada admite cualquier nombre.

La papelera, las versiones antiguas y los enlaces compartidos no se incluyen en la copia. Consulta
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Pérdida del inicio de sesión en dos pasos {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

Si alguien ha perdido tanto el teléfono como sus códigos de recuperación: ejecuta `kept reset-2fa <username>`
en el servidor (con `--data-dir`, o dentro del contenedor).

<!-- #endregion lost-2fa -->

## 8. Resolución de problemas {#_8-troubleshooting}

<!-- #region troubleshooting -->

**"El disco con los datos es de solo lectura".** En NTFS, Windows puede haber dejado el disco marcado como
en uso: desactiva el inicio rápido, apaga Windows por completo o ejecuta `chkdsk`. En ext4 y otros, Linux
hace esto tras errores de disco: comprueba el disco con `fsck`.

**"La base de datos está dañada".** Suele ocurrir tras un corte de luz. Tus archivos son archivos normales
y no se ven afectados. El mensaje indica la copia diaria más reciente en `.kept/backups`: cópiala sobre
`.kept/db.sqlite` y borra los archivos `-wal` y `-shm` que están junto a él. Se conservan siete copias
diarias.
Todo queda como estaba ese día. Se reactivan las sesiones que cerraste desde entonces en tus dispositivos.
Los enlaces y las contraseñas de aplicación que eliminaste vuelven a funcionar. Si cambiaste tu contraseña, vuelve a valer la anterior. Revisa todo esto.

**El disco está completamente lleno.** Todavía puedes iniciar sesión: KeptBox reserva 80 MB para ello y
los libera cuando el disco se llena. Elimina archivos y vacía la papelera, y ese espacio volverá a quedar
reservado.

- **"Las claves de acceso requieren abrir el servidor por su nombre de dominio con HTTPS"**: estás usando
  una dirección IP o HTTP sin cifrar. Usa una de las opciones de
  [Acceder desde fuera](#3-reaching-it-from-outside).
- **Se cierra la sesión justo después de iniciar sesión, detrás de un proxy**: el proxy indica HTTPS pero
  el navegador usa HTTP (o al revés). Comprueba `KEPT_PUBLIC_URL` y que el proxy envíe `X-Forwarded-Proto`.
- **La aplicación de Android dice Sin conexión tras volver a instalar el servidor**: ahora es otro servidor y la aplicación
  no envía nada a una dirección de casa que no conoce. Cierra sesión en *Ajustes* y vuelve a iniciar sesión.
- **Las subidas se detienen en 1 MB detrás de nginx**: falta `client_max_body_size 0`.
- **No llegan las actualizaciones en tiempo real detrás de nginx**: falta `proxy_buffering off`.
- **"cannot watch every folder" en el registro**: árboles de carpetas muy grandes alcanzan el límite de
  Linux de carpetas vigiladas. Súbelo (`sudo sysctl fs.inotify.max_user_watches=1048576`); hasta entonces,
  KeptBox busca cambios ahí cada 15 minutos.
- **"withholding removals" en el registro**: desaparecieron muchos archivos a la vez y KeptBox evitó
  olvidarlos por si el disco no estaba montado. Si los borraste de verdad, el siguiente escaneo cuando el
  almacenamiento vuelva lo confirmará. Consulta [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **"KeptBox no tiene permiso para esto en el disco del servidor"**: el archivo o la carpeta pertenece a otro
  usuario del servidor. Esto ocurre cuando otro programa guarda archivos allí, a menudo un contenedor que se
  ejecuta como root (por ejemplo, un descargador de música). Pásalos al usuario con el que se ejecuta KeptBox,
  el uid 1000 en Docker salvo que `KEPT_UID` indique otra cosa: `sudo chown -R 1000:1000 /path/to/the/folder`.
  Para que no vuelva a pasar, haz que ese contenedor se ejecute con el mismo usuario (`user: "1000:1000"` en
  su archivo compose, o sus variables `PUID` y `PGID`).
- **Un disco duro que nunca entra en reposo**: cuando nadie lo usa, KeptBox deja los discos en paz salvo una
  revisión completa al día. Si has elegido un intervalo corto en `KEPT_SCAN_INTERVAL`, quita ese ajuste. Las agrupaciones de discos
  (carpetas compartidas de Unraid, mergerfs) no avisan de los cambios. KeptBox las revisa cada 15 minutos, pero solo mientras
  alguien usa KeptBox. Si todos los cambios se hacen a través de la agrupación o de KeptBox, basta con `KEPT_SCAN_INTERVAL=24h`.
  En el sistema puedes configurar cuándo entra en reposo el disco, por ejemplo con `hdparm -S`. Una copia de seguridad
  u otro programa pueden mantenerlo activo.
- **El disco duro sale del reposo cada vez que abres KeptBox**: la base de datos está en ese disco. Si el equipo tiene un SSD, pásala al SSD
  (`KEPT_FAST_DIR`, consulta [Qué disco usar](#which-disk)).
- **"Al servidor se le acaba el espacio en disco"**: se rechazan las subidas si quedarían menos de 512 MB
  libres, para que siempre se pueda escribir en la base de datos.
- Consulta el registro con `docker compose logs -f` o `journalctl -u keptbox -f`.

<!-- #endregion troubleshooting -->
