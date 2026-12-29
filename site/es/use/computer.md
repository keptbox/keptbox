---
description: "Mantén las carpetas de tu ordenador Windows, macOS o Linux iguales a las de tu servidor KeptBox: instala el programa de escritorio, elige carpetas, archivos bajo demanda."
---

# En tu ordenador

El programa de escritorio mantiene las carpetas de tu ordenador iguales que en tu servidor, o solo hace una copia de seguridad. Es para Windows y Linux, en PCs con procesador Intel o AMD, y para Macs. También tienes la aplicación web y tus archivos como una [unidad de red](/use/webdav).

<Shot name="computer" alt="El programa de escritorio mientras mantiene los archivos iguales" />

## Instálalo en Windows {#install-it-on-windows}

Para Windows 10 o posterior.

1. Descarga [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) y ábrelo.
2. Windows aún no conoce el instalador y dice «Windows protegió tu PC». Haz clic en **Más información** y luego en **Ejecutar de todos modos**.
3. KeptBox se instala para tu cuenta y se abre. No necesita administrador.

## Instálalo en un Mac {#install-it-on-a-mac}

Para macOS 13 o posterior, en Macs con procesador de Apple o Intel.

1. Descarga [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg), ábrelo y arrastra **KeptBox** a **Aplicaciones**.
2. Abre KeptBox desde Aplicaciones. macOS aún no lo conoce y dice que no se abrió. Haz clic en **Hecho**, no en *Mover a la papelera*.
3. Abre **Ajustes del sistema → Privacidad y seguridad**, baja hasta *«KeptBox» estaba bloqueado* y haz clic en **Abrir de todos modos**. macOS puede volver a preguntarte esto con cada nueva versión que descargues.

## Instálalo en Linux {#install-it}

| Tu sistema | Archivo | Cómo |
|---|---|---|
| Cualquier Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Hazlo ejecutable y ábrelo |
| Debian 12, Ubuntu 22.04, Mint 21 y posteriores | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 y posteriores | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**La AppImage** es un solo archivo que se ejecuta sin instalarse. Ponlo donde pueda quedarse, como una carpeta *Applications* en tu carpeta personal. Haz clic derecho en él, abre sus propiedades y permite que se ejecute como programa (o `chmod +x KeptBox-x86_64.AppImage`), y luego haz doble clic. Se añade solo al menú. ¿Dice que falta FUSE? Instala `fuse3` o inícialo con `--appimage-extract-and-run`.

### Nuevas versiones con las actualizaciones de tu sistema {#repository}

Añade una vez el repositorio de paquetes de KeptBox, y las nuevas versiones del programa de ordenador llegarán con las demás actualizaciones de tu sistema. Está firmado, así que tu sistema rechaza los paquetes que no son nuestros.
No importa si KeptBox ya está instalado.

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` y `zypper` preguntan una vez si confiar en la clave de los paquetes de KeptBox.

## Iniciar {#start}

1. Abre KeptBox e inicia sesión con la dirección de tu servidor y tu cuenta.
2. Elige qué sincronizar: todos tus archivos o algunas carpetas.
3. Cierra la ventana. KeptBox sigue en la bandeja, junto al reloj (en un Mac, en la barra de menús). A partir de ahora se inicia con el ordenador; puedes desactivarlo en
   los ajustes.

**¿Más de un disco en el servidor?** Elige en **Disco en el servidor** dónde va la carpeta. Mientras un disco no está conectado, su carpeta espera, y no se elimina nada
en ningún lado.

Lo que cambias en el ordenador está en el servidor unos dos segundos después, y al revés.

### En ambos sentidos o solo copia de seguridad {#backup-only}

Lo eliges para cada carpeta al añadirla, y puedes cambiarlo después en **Folders**:

| Qué ocurre | Keep both the same | Back up only |
| --- | --- | --- |
| Un archivo es nuevo o se modifica en el ordenador | Va al servidor | Va al servidor, y el anterior queda en sus [versiones](/use/undo#old-versions) |
| Un archivo se borra en el ordenador | Va a la papelera en el servidor | Se queda en el servidor |
| Un archivo es nuevo o se modifica en el servidor | Viene al ordenador | No viene |
| Un archivo se borra en el servidor | También se quita del ordenador | Se queda en el ordenador y solo vuelve a enviarse si lo cambias |

Una tercera forma, **Back up into the vault**, está [más abajo](#into-the-vault).

Cambiarlo no borra nada. Cuando vuelves a **Keep both the same**, lo que solo está en el servidor también viene al ordenador.

### Solo algunas carpetas o archivos {#only-some}

En **Folders** puedes dejar fuera subcarpetas: se quedan en el servidor y no ocupan espacio aquí.

En **Files to sync** (o **Files to back up**) eliges qué archivos van, para cada carpeta:

- **Only what I choose**: solo fotos, vídeos, música o documentos, o archivos según el final de su nombre, como `mp3, flac`.
- **All but what I choose**: todo excepto eso, como `iso, zip`.
- **Hidden files**: desactívalo y archivos como `.env` o `.git` se quedan donde están.

Esto nunca elimina ningún archivo. Uno que deja de sincronizarse se queda en el ordenador y en el servidor, y sus cambios ya no pasan de uno a otro.

**Files on demand** (Linux) muestra todos los archivos y descarga uno cuando lo abres. Necesita `fuse3`. Actívalo cuando añadas una carpeta, o más tarde en **Folders**.

### En la caja fuerte {#into-the-vault}

Una carpeta puede tener copia de seguridad en tu [caja fuerte](/use/vault), donde ni siquiera el servidor puede leerla. Elige **Back up into the vault** al añadir la carpeta y
escribe una vez la contraseña de la caja fuerte. A partir de entonces va sola, también mientras la caja fuerte está bloqueada.

- Cada archivo se cifra en el ordenador antes de enviarse. El ordenador no guarda ni la contraseña ni ninguna clave que abra la caja fuerte, y no puede leer lo que hay en ella.
- **Los archivos de tu ordenador se quedan como están**, legibles para cualquiera que use el ordenador. Cifra también el disco del ordenador si este pudiera perderse o ser robado.
- Lo que borras o renombras en el ordenador se queda en la caja fuerte. Cuando un archivo cambia, la caja fuerte conserva el más nuevo.
- Lo que eliminas en la caja fuerte no vuelve por sí solo. Si se eliminan todos los archivos de una carpeta allí, se vuelven a enviar todos.
- ¿Perdiste el ordenador? Abre la caja fuerte en un navegador o en la aplicación y quítalo de la lista en **Dispositivos**.

Una carpeta que ya sincronizas o de la que ya haces copia no se mueve a la caja fuerte por esto. Deja primero de sincronizarla, vuelve a añadirla con **Back up into the vault** y elimina del servidor y de su papelera la copia
que no está cifrada.

## Escritorio, Documentos e Imágenes {#own-folders}

**Hacer copia de este ordenador**, en la primera página y en **Carpetas**, guarda estas tres en tu servidor al instante. Se quedan donde están. En el servidor están
en una carpeta con el nombre del ordenador. Solo tienen copia de seguridad, así que lo que borras en el ordenador se queda en el servidor; elige **Keep both the same** si lo prefieres de otro modo. ¿También tienes todo **Mis archivos** en este ordenador? Entonces esa carpeta se deja fuera allí, para que nada esté dos veces en el ordenador. Las carpetas que mantiene OneDrive quedan fuera, y también las bibliotecas de Fotos, Música y TV en un Mac.

## Con batería {#on-battery}

**Ajustes → Pausar con batería**: no se envía ni se trae nada hasta que el ordenador se vuelva a conectar. **Reanudar** continúa al instante.

## En tu gestor de archivos {#in-your-file-manager}

**En Windows y en un Mac** hay dos interruptores en los ajustes:

- **Iconos de estado en los archivos**: una marca verde está en el servidor, las flechas azules están de camino allí, el rojo no se puede conservar. En un Mac, macOS lo pregunta una vez en Ajustes del sistema;
  el clic derecho también tiene un menú de KeptBox. En Windows, un administrador lo acepta una vez. Cierra sesión y vuelve a entrar si los iconos no aparecen.
- **Mostrar como un disco**: tus carpetas de KeptBox a la izquierda del Explorador de archivos y en Este equipo, o en la barra lateral del Finder.

**En Dolphin**, el gestor de archivos de KDE, cada archivo muestra si está en el servidor, y al hacer clic derecho tiene un menú de KeptBox. Actívalo en **Settings → Show in Dolphin**. Necesita KDE Plasma 6.

## En el menú Compartir {#in-the-share-menu}

Los archivos que no están en ninguna de tus carpetas de KeptBox se pueden subir desde donde estén. Selecciónalos, abre el menú Compartir y elige KeptBox. Una ventana pequeña
muestra los archivos y pregunta a qué carpeta de tu servidor van; recuerda la última. No se reemplaza nada en el servidor: un archivo cuyo nombre ya
esté ocupado recibe un número.

- **Linux, KDE**: clic derecho, **Compartir → Subir a KeptBox**. Activa primero **Ajustes → Mostrar en Dolphin**, y cierra sesión y vuelve a entrar una vez. En Thunar está en
  **Enviar a**, en Nemo en el menú del clic derecho y en Archivos de GNOME en **Scripts**.
- **Mac**: clic derecho, **Compartir → KeptBox**. Activa primero **Ajustes → KeptBox en el menú Compartir**.
- **Windows**: clic derecho, **Enviar a → KeptBox**. En Windows 11 está en **Mostrar más opciones**.

## Nuevas versiones {#new-versions}

Una vez al día KeptBox busca una nueva versión en GitHub y la muestra en su ventana. Puedes desactivarlo en la configuración, o hacer clic en **Comprobar ahora** allí. Nada se instala solo:

- La AppImage se reemplaza al hacer clic en **Install**, después de comprobar su firma. Luego haz clic en **Start again**. AppImageUpdate y programas similares también pueden actualizarla y descargar solo lo que cambió.
- Un paquete para Linux llega con las actualizaciones de tu sistema si añadiste [el repositorio](#repository).
- En Windows, en un Mac y para un paquete sin el repositorio, **Descargar** abre la página de la versión. Instala la nueva igual que la primera.

## Quitarlo {#remove-it}

En Windows: **Configuración → Aplicaciones → Aplicaciones instaladas → KeptBox → Desinstalar**.

En un Mac: desactiva **Iniciar con el ordenador** y **Mostrar como un disco** en los ajustes, cierra KeptBox desde la barra de menús y muévelo de Aplicaciones a la papelera.

En Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` o `sudo pacman -R keptbox-desktop`. Elimina la AppImage. Tus carpetas sincronizadas se quedan como están, en el ordenador y en el servidor. La configuración está en `~/.config/KeptBox`, en Windows en `%AppData%\KeptBox`, en un Mac en
`~/Library/Application Support/KeptBox`.
