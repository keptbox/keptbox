# Trasladar a otra máquina

Todo lo que sabe KeptBox está en su carpeta de datos: los archivos, las cuentas, los elementos compartidos, las versiones y los ajustes. Llévate esa carpeta y la nueva máquina será exactamente como la anterior.

::: tip ¿Solo otro disco?
En la misma máquina, `kept move` lo hace por ti y comprueba cada byte: [Qué disco](/start/disk).
:::

## 1. Detén el servidor antiguo {#_1-stop-the-old-server}

No copies nunca la carpeta de un servidor en marcha: la base de datos podría quedar copiada a medias.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Copia la carpeta de datos {#_2-copy-the-data-folder}

Es `./data` con Docker y `/srv/kept` con el servicio de systemd. Si dentro hay un archivo llamado `location`, tus datos se movieron a otro disco: ese archivo indica dónde están, y esa es la carpeta que debes copiar.

En la máquina nueva, con tus propios nombres en la dirección:

::: code-group

```sh [Docker]
mkdir keptbox && cd keptbox
rsync -aH --info=progress2 you@old-server:keptbox/data/ ./data/
rsync you@old-server:keptbox/compose.yml .
```

```sh [systemd]
sudo rsync -aH --info=progress2 you@old-server:/srv/kept/ /srv/kept/
sudo chown -R kept:kept /srv/kept
```

:::

Fíjate en la `/` al final de ambas carpetas. Con systemd, [instala KeptBox](/start/linux) primero en la máquina nueva y vuelve a detenerlo. La cuenta con la que inicies sesión en la máquina antigua debe tener permiso para leer la carpeta.

## 3. Inicia el nuevo {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Usa la misma versión de KeptBox o una más reciente. Inicia sesión como antes, con la misma contraseña.

## 4. Apunta todo hacia él {#_4-point-everything-to-it}

- Si la dirección ha cambiado, actualiza `KEPT_PUBLIC_URL` con la [nueva](/start/outside) y cambia la dirección en la aplicación en la parte superior de *Ajustes*.
  También puedes volver a iniciar sesión en la nueva dirección. Si usas la misma cuenta, el teléfono conserva sus archivos y no vuelve a enviarlo todo.
- Las claves de acceso pertenecen a un nombre de host. Si ahora es otro, inicia sesión con tu contraseña y vuelve a añadirlas.
- Los enlaces que compartiste antes solo funcionan si la dirección sigue siendo la misma.

Conserva la carpeta antigua hasta que hayas abierto algunos archivos y fotos en la máquina nueva.

::: warning Solo uno a la vez
No sigas usando ambos. No saben nada el uno del otro, y lo que añadas en uno faltará en el otro.
:::
