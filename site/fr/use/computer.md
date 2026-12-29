---
description: "Gardez les dossiers de votre ordinateur Windows, macOS ou Linux identiques à ceux de votre serveur KeptBox : installez le programme de bureau, choisissez des dossiers, des fichiers à la demande."
---

# Sur votre ordinateur

Le programme de bureau garde les dossiers de votre ordinateur identiques à ceux de votre serveur, ou les sauvegarde seulement. Il est destiné à Windows et Linux, sur les PC dotés d'un processeur Intel ou AMD, et aux Mac. Il y a aussi l'application web, et vos fichiers comme [lecteur réseau](/use/webdav).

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
3. Ouvrez **Réglages Système → Confidentialité et sécurité**, faites défiler jusqu'à *« KeptBox » a été bloqué* et cliquez sur **Ouvrir quand même**. macOS peut vous le redemander à chaque nouvelle version que vous téléchargez.

## Installer sous Linux {#install-it}

| Votre système | Fichier | Comment |
|---|---|---|
| N'importe quel Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Rendez-le exécutable et ouvrez-le |
| Debian 12, Ubuntu 22.04, Mint 21 et plus récents | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 et plus récents | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**L'AppImage** est un seul fichier qui s'exécute sans être installé. Placez-le où il peut rester, par exemple dans un dossier *Applications* de votre dossier personnel. Faites un clic droit dessus, ouvrez ses propriétés et autorisez son exécution comme programme (ou `chmod +x KeptBox-x86_64.AppImage`), puis double-cliquez dessus. Elle s'ajoute au menu. S'il indique que FUSE est absent, installez `fuse3` ou lancez-la avec `--appimage-extract-and-run`.

### Nouvelles versions avec les mises à jour de votre système {#repository}

Ajoutez une fois le dépôt de paquets de KeptBox, et les nouvelles versions du programme d'ordinateur arrivent avec les autres mises à jour de votre système. Il est signé, votre système refuse donc les paquets qui ne viennent pas de nous.
Peu importe si KeptBox est déjà installé.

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

`dnf` et `zypper` demandent une fois s'il faut faire confiance à la clé des paquets de KeptBox.

## Démarrer {#start}

1. Ouvrez KeptBox et connectez-vous avec l'adresse de votre serveur et votre compte.
2. Choisissez ce qu'il faut synchroniser : tous vos fichiers ou certains dossiers.
3. Fermez la fenêtre. KeptBox continue dans la zone de notification, près de l'horloge (sur un Mac dans la barre des menus). Il démarre avec l'ordinateur à partir de maintenant ; vous pouvez désactiver cela dans les paramètres.

**Plus d'un disque sur le serveur ?** Choisissez sous **Disque sur le serveur** où va le dossier. Tant qu'un disque n'est pas connecté, son dossier attend, et rien n'est supprimé d'un côté ou de l'autre.

Ce que vous modifiez sur l'ordinateur est sur le serveur environ deux secondes plus tard, et inversement.

### Dans les deux sens, ou seulement en sauvegarde {#backup-only}

Vous choisissez cela pour chaque dossier lorsque vous l'ajoutez, et vous pouvez le changer plus tard sous **Folders** :

| Ce qui se passe | Keep both the same | Back up only |
| --- | --- | --- |
| Un fichier est nouveau ou modifié sur l'ordinateur | Il va sur le serveur | Il va sur le serveur, et l'ancien reste dans ses [versions](/use/undo#old-versions) |
| Un fichier est supprimé sur l'ordinateur | Il va dans la corbeille sur le serveur | Il reste sur le serveur |
| Un fichier est nouveau ou modifié sur le serveur | Il arrive sur l'ordinateur | Il n'arrive pas |
| Un fichier est supprimé sur le serveur | Il est aussi retiré de l'ordinateur | Il reste sur l'ordinateur et n'est renvoyé que si vous le modifiez |

Une troisième option, **Back up into the vault**, est décrite [plus bas](#into-the-vault).

Changer cela ne supprime rien. Quand vous revenez à **Keep both the same**, ce qui est seulement sur le serveur arrive aussi sur l'ordinateur.

### Seulement certains dossiers ou fichiers {#only-some}

Sous **Folders**, vous pouvez exclure des sous-dossiers : ils restent sur le serveur et ne prennent aucune place ici.

Sous **Files to sync** (ou **Files to back up**), vous choisissez quels fichiers sont envoyés, pour chaque dossier :

- **Only what I choose** : uniquement les photos, vidéos, musiques ou documents, ou des fichiers selon la fin de leur nom, comme `mp3, flac`.
- **All but what I choose** : tout sauf ceux-là, comme `iso, zip`.
- **Hidden files** : désactivez-le et les fichiers comme `.env` ou `.git` restent où ils sont.

Cela ne supprime jamais de fichier. Un fichier qui n'est plus synchronisé reste sur l'ordinateur et sur le serveur, et ses modifications ne passent plus de l'un à l'autre.

**Files on demand** (Linux) affiche tous les fichiers et en télécharge un lorsque vous l'ouvrez. Il a besoin de `fuse3`. Activez-le lorsque vous ajoutez un dossier, ou plus tard sous **Folders**.

### Dans le coffre {#into-the-vault}

Vous pouvez sauvegarder un dossier dans votre [coffre](/use/vault), où même le serveur ne peut pas en lire le contenu. Choisissez **Back up into the vault** quand vous ajoutez le dossier et
saisissez le mot de passe du coffre une seule fois. Ensuite, la sauvegarde se fait toute seule, même quand le coffre est verrouillé.

- Chaque fichier est chiffré sur l'ordinateur avant l'envoi. L'ordinateur ne garde ni le mot de passe ni aucune clé permettant d'ouvrir le coffre. Il ne peut pas en lire le contenu.
- **Les fichiers sur votre ordinateur restent tels quels**. Toute personne qui utilise l'ordinateur peut les lire. Si vous risquez de perdre votre ordinateur ou de vous le faire voler, chiffrez aussi son disque.
- Ce que vous supprimez ou renommez sur l'ordinateur reste dans le coffre. Si vous modifiez un fichier, le coffre garde la version la plus récente.
- Ce que vous supprimez dans le coffre ne revient pas tout seul. Mais si vous y supprimez tous les fichiers d'un dossier, l'ordinateur les renvoie tous.
- Vous avez perdu votre ordinateur ? Ouvrez le coffre dans un navigateur ou dans l'application et retirez l'ordinateur de la liste sous **Appareils**.

Cette option ne déplace pas dans le coffre les dossiers que vous synchronisez ou sauvegardez déjà. Pour un tel dossier, arrêtez d'abord la synchronisation, ajoutez-le à nouveau avec **Back up into the vault**, puis supprimez la copie
non chiffrée du serveur et de sa corbeille.

## Bureau, Documents et Images {#own-folders}

**Sauvegarder cet ordinateur**, sur la première page et sous **Dossiers**, garde ces trois dossiers sur votre serveur aussitôt. Ils restent là où ils sont. Sur le serveur, ils se trouvent
dans un dossier portant le nom de l'ordinateur. Ils sont seulement sauvegardés, donc ce que vous supprimez sur l'ordinateur reste sur le serveur ; choisissez **Keep both the same** si vous voulez faire autrement. Vous gardez aussi tout le contenu de **Mes fichiers** sur cet ordinateur ? Le dossier de sauvegarde est alors exclu de **Mes fichiers** sur cet ordinateur pour éviter les doublons. Les dossiers que OneDrive garde sont laissés de côté, tout comme les bibliothèques Photos, Musique et TV sur un Mac.

## Sur batterie {#on-battery}

**Paramètres → Mettre en pause sur batterie** : rien n'est envoyé ni récupéré tant que l'ordinateur n'est pas rebranché. **Reprendre** continue aussitôt.

## Dans votre gestionnaire de fichiers {#in-your-file-manager}

**Sur Windows et sur un Mac**, il y a deux interrupteurs dans les paramètres :

- **Icônes d'état sur les fichiers** : une coche verte est sur le serveur, des flèches bleues sont en route vers le serveur, le rouge ne peut pas être gardé. Sur un Mac, macOS demande une fois dans les Réglages Système ; un clic droit propose aussi un menu KeptBox. Sous Windows, un administrateur donne son accord une fois. Déconnectez-vous puis reconnectez-vous si les icônes n'apparaissent pas.
- **Afficher comme un disque** : vos dossiers KeptBox à gauche de l'Explorateur de fichiers et dans Ce PC, ou dans la barre latérale du Finder.

**Dans Dolphin**, le gestionnaire de fichiers de KDE, chaque fichier indique s'il est sur le serveur, et un clic droit propose un menu KeptBox. Activez-le sous **Settings → Show in Dolphin**. Il nécessite KDE Plasma 6.

## Dans le menu Partager {#in-the-share-menu}

Les fichiers qui ne se trouvent dans aucun de vos dossiers KeptBox peuvent être envoyés depuis l'endroit où ils sont. Sélectionnez-les, ouvrez le menu Partager et choisissez KeptBox. Une petite fenêtre affiche les fichiers et vous demande dans quel dossier de votre serveur les placer ; elle mémorise le dernier utilisé. Rien n'est remplacé sur le serveur : un fichier dont le nom est déjà pris reçoit un numéro.

- **Linux, KDE** : clic droit, **Partager → Envoyer vers KeptBox**. Activez d'abord **Paramètres → Show in Dolphin**, puis déconnectez-vous et reconnectez-vous une fois. Dans Thunar, c'est sous **Envoyer vers**, dans Nemo dans le menu du clic droit, dans Fichiers de GNOME sous **Scripts**.
- **Mac** : clic droit, **Partager → KeptBox**. Activez d'abord **Paramètres → KeptBox in the Share menu**.
- **Windows** : clic droit, **Envoyer vers → KeptBox**. Sous Windows 11, c'est sous **Afficher plus d'options**.

## Nouvelles versions {#new-versions}

Une fois par jour, KeptBox recherche une nouvelle version sur GitHub et l'affiche dans sa fenêtre. Vous pouvez désactiver cela dans les paramètres, ou y cliquer sur **Vérifier maintenant**. Rien ne s'installe tout seul :

- L'AppImage est remplacée lorsque vous cliquez sur **Install**, après vérification de sa signature. Cliquez ensuite sur **Start again**. AppImageUpdate et des programmes similaires peuvent aussi la mettre à jour, en ne téléchargeant que ce qui a changé.
- Un paquet pour Linux arrive avec les mises à jour de votre système si vous avez ajouté [le dépôt](#repository).
- Sous Windows, sur un Mac et pour un paquet sans le dépôt, **Download** ouvre la page de la version. Installez la nouvelle comme la première.

## Le désinstaller {#remove-it}

Sous Windows : **Paramètres → Applications → Applications installées → KeptBox → Désinstaller**.

Sur un Mac : désactivez **Démarrer avec l'ordinateur** et **Afficher comme un disque** dans les paramètres, quittez KeptBox depuis la barre des menus et déplacez-le des Applications vers la corbeille.

Sous Linux : `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` ou `sudo pacman -R keptbox-desktop`. Supprimez l'AppImage. Vos dossiers synchronisés restent tels quels, sur l'ordinateur et sur le serveur. Les paramètres se trouvent dans `~/.config/KeptBox`, sous Windows dans `%AppData%\KeptBox`, sur un Mac dans
`~/Library/Application Support/KeptBox`.
