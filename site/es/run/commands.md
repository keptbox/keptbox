# Todos los comandos

KeptBox es un solo programa, `kept`. Rara vez necesitarás más que `serve`, que inicia el servidor. El resto sirve para cuidarlo.

::: tip Dónde ejecutarlos
Con **Docker**, ejecútalos en la carpeta donde está `compose.yml`. Con **systemd**, ejecútalos como el usuario `kept` e indica la carpeta de datos con `--data-dir`. Cada comando explica lo que sabe hacer con `-h`, por ejemplo `kept move -h`.
:::

| Comando | Qué hace | El servidor |
|---|---|---|
| [`kept serve`](#start-the-server) | Inicia el servidor | |
| [`kept backup`](#copy-the-database) | Copia la base de datos | Puede estar en marcha |
| [`kept restore`](#bring-back-an-encrypted-backup) | Recupera archivos de una copia cifrada | No hace falta |
| [`kept move`](#move-the-data-to-another-disk) | Lleva los datos a otro disco | Detenido |
| [`kept database copy`](#change-the-database) | Copia entre SQLite y PostgreSQL | Detenido |
| [`kept update`](#update-and-go-back) | Instala una versión nueva o vuelve a la anterior | Puede estar en marcha, o detenido para volver atrás |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Desactiva el inicio de sesión en dos pasos de una persona | Puede estar en marcha |
| [`kept version`](#which-version) | Muestra qué versión es | Puede estar en marcha |

## Iniciar el servidor {#start-the-server}

El servicio o el contenedor hace esto por ti. A mano, para probar algo:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Todas sus opciones también son [ajustes](/run/settings).

## Copiar la base de datos {#copy-the-database}

Es seguro hacerlo con el servidor en marcha. Muestra dónde queda la copia.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Esto copia solo la base de datos, sin tus archivos: consulta [Copias de seguridad](/run/backups).

## Recuperar una copia cifrada {#bring-back-an-encrypted-backup}

Solo necesita la copia y su frase de contraseña, incluso en una máquina que nunca ha tenido KeptBox. La carpeta de destino debe estar vacía.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Mover los datos a otro disco {#move-the-data-to-another-disk}

Comprueba el espacio, copia, verifica cada byte y solo entonces hace el cambio. La copia antigua se queda hasta que la borres.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

Cuando todo funcione, borra la copia antigua:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Si el disco volvió a conectarse en otra ruta, indica dónde están ahora los datos con `--found /new/path/keptbox` en lugar de la carpeta. Más información en [Qué disco](/start/disk).

## Cambiar la base de datos {#change-the-database}

La forma sencilla es desde *Administración → Servidor → Base de datos* en la aplicación web. A mano, con el servidor detenido:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

La base de datos desde la que copias no cambia. En [PostgreSQL](/run/database) tienes toda la explicación, también para volver atrás.

## Actualizar y volver atrás {#update-and-go-back}

Con Docker, lo que se actualiza es la imagen:

```sh
docker compose pull && docker compose up -d
```

Sin Docker:

```sh
sudo kept update --check    # solo indica si hay una versión más reciente
sudo kept update
sudo systemctl restart keptbox
```

Para volver a la versión anterior, consulta [Actualizaciones y vuelta atrás](/run/updates).

## Ayudar a alguien que no puede iniciar sesión {#help-someone-who-cannot-sign-in}

Para una persona que ha perdido el teléfono y sus códigos de recuperación:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Qué versión es {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Ver el registro {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
