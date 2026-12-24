---
description: "Gardez les dossiers de votre ordinateur Windows, macOS ou Linux identiques à ceux de votre serveur KeptBox : installez le programme de bureau, choisissez des dossiers, des fichiers à la demande."
---

# Sur votre ordinateur

Le programme de bureau garde les dossiers de votre ordinateur identiques à ceux de votre serveur, dans les deux sens. Il est destiné à Windows et Linux, sur les PC dotés d'un processeur Intel ou AMD, et aux Mac. Il y a aussi l'application web, et vos fichiers comme [lecteur réseau](/use/webdav).

<Shot name="computer" alt="Le programme de bureau pendant qu'il garde les fichiers identiques" />

## Installer sous Windows {#install-it-on-windows}

Pour Windows 10 et plus récent.

1. Téléchargez [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) et ouvrez-le.
2. Windows ne connaît pas encore le programme d'installation et affiche « Windows a protégé votre ordinateur ». Cliquez sur **Plus d'infos**, puis sur **Exécuter quand même**.
3. KeptBox s'installe pour votre compte et s'ouvre. Il n'a pas besoin d'un administrateur.

## Installer sur un Mac {#install-it-on-a-mac}

Pour macOS 13 et plus récent, sur les Mac avec un processeur Apple ou Intel.

1. Téléchargez [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg), ouvrez-le et faites glisser **KeptBox** dans **Applications**.
2. Ouvrez KeptBox depuis Applications. macOS ne le connaît pas encore et dit qu'il n'a pas été ouvert. Cliquez sur **Terminé**, et non sur *Déplacer vers la corbeille*.
3. Ouvrez **Réglages Système → Confidentialité et sécurité**, faites défiler jusqu'à *« KeptBox » a été bloqué* et cliquez sur **Ouvrir quand même**. Cela n'est nécessaire qu'une fois.

## Installer sous Linux {#install-it}

| Votre système | Fichier | Comment |
|---|---|---|
| N'importe quel Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Rendez-le exécutable et ouvrez-le |
| Debian 12, Ubuntu 22.04, Mint 21 et plus récents | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 et plus récents | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**L'AppImage** est un seul fichier qui s'exécute sans être installé. Placez-le où il peut rester, par exemple dans un dossier *Applications* de votre dossier personnel. Faites un clic droit dessus, ouvrez ses propriétés et autorisez son exécution comme programme (ou `chmod +x KeptBox-x86_64.AppImage`), puis double-cliquez dessus. Elle s'ajoute au menu. S'il indique que FUSE est absent, installez `fuse3` ou lancez-la avec `--appimage-extract-and-run`.

## Démarrer {#start}

1. Ouvrez KeptBox et connectez-vous avec l'adresse de votre serveur et votre compte.
2. Choisissez ce qu'il faut synchroniser : tous vos fichiers ou certains dossiers.
3. Fermez la fenêtre. KeptBox continue dans la zone de notification, près de l'horloge (sur un Mac dans la barre des menus). Il démarre avec l'ordinateur à partir de maintenant ; vous pouvez désactiver cela dans les paramètres.

**Plus d'un disque sur le serveur ?** Choisissez sous **Disque sur le serveur** où va le dossier. Tant qu'un disque n'est pas connecté, son dossier attend, et rien n'est supprimé d'un côté ou de l'autre.

Ce que vous modifiez sur l'ordinateur apparaît sur le serveur environ deux secondes plus tard, et inversement. Sous **Folders**, vous pouvez exclure des sous-dossiers : ils restent sur le serveur et ne prennent aucune place ici.

**Files on demand** (Linux) affiche tous les fichiers et en télécharge un lorsque vous l'ouvrez. Il a besoin de `fuse3`. Activez-le lorsque vous ajoutez un dossier, ou plus tard sous **Folders**.

## Dans votre gestionnaire de fichiers {#in-your-file-manager}

**Sur Windows et sur un Mac**, il y a deux interrupteurs dans les paramètres :

- **Icônes d'état sur les fichiers** : une coche verte est sur le serveur, des flèches bleues sont en route vers le serveur, le rouge ne peut pas être gardé. Sur un Mac, macOS demande une fois dans les Réglages Système ; un clic droit propose aussi un menu KeptBox. Sous Windows, un administrateur donne son accord une fois. Déconnectez-vous puis reconnectez-vous si les icônes n'apparaissent pas.
- **Afficher comme un disque** : vos dossiers KeptBox à gauche de l'Explorateur de fichiers et dans Ce PC, ou dans la barre latérale du Finder.

**Dans Dolphin**, le gestionnaire de fichiers de KDE, chaque fichier indique s'il est sur le serveur, et un clic droit propose un menu KeptBox. Activez-le sous **Settings → Show in Dolphin**. Il nécessite KDE Plasma 6.

## Nouvelles versions {#new-versions}

Une fois par jour, KeptBox recherche une nouvelle version sur GitHub et l'affiche dans sa fenêtre. Vous pouvez désactiver cela dans les paramètres, ou y cliquer sur **Vérifier maintenant**. Rien ne s'installe tout seul :

- L'AppImage est remplacée lorsque vous cliquez sur **Install**, après vérification de sa signature. Cliquez ensuite sur **Start again**.
- Sous Windows, sur un Mac et pour un paquet, **Download** ouvre la page de la version. Installez la nouvelle comme la première.

## Le désinstaller {#remove-it}

Sous Windows : **Paramètres → Applications → Applications installées → KeptBox → Désinstaller**.

Sur un Mac : désactivez **Démarrer avec l'ordinateur** et **Afficher comme un disque** dans les paramètres, quittez KeptBox depuis la barre des menus et déplacez-le des Applications vers la corbeille.

Sous Linux : `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` ou `sudo pacman -R keptbox-desktop`. Supprimez l'AppImage. Vos dossiers synchronisés restent tels quels, sur l'ordinateur et sur le serveur. Les paramètres se trouvent dans `~/.config/KeptBox`, sous Windows dans `%AppData%\KeptBox`, sur un Mac dans
`~/Library/Application Support/KeptBox`.
