# Installer KeptBox

KeptBox est un programme unique, sans autre service à faire tourner. Un Raspberry Pi 4 ou un VPS
de 1 Go suffit. Vos fichiers sont stockés comme des fichiers ordinaires dans le dossier de données.

- [1. Démarrer KeptBox](#1-start-it) : Docker, ou le binaire avec systemd
- [2. Premiers pas](#2-first-steps)
- [3. Y accéder de l'extérieur](#3-reaching-it-from-outside) : Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Connecter un gestionnaire de fichiers et rclone (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Sauvegardes](#5-backups)
- [6. Mettre à jour et revenir en arrière](#6-updating-and-rolling-back)
- [7. Réglages](#7-settings)
- [8. Dépannage](#8-troubleshooting)

## 1. Démarrer KeptBox {#_1-start-it}

### Avec Docker (recommandé) {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # ou : podman compose up -d
```

Ouvrez `http://<this machine>:8080`. Les fichiers sont rangés dans `./data/files/<username>/`.

Le serveur tourne sous l'identité du propriétaire de `./data`, jamais en tant que root. Un dossier neuf,
que Docker crée en tant que root, est attribué à l'uid 1000 au premier démarrage (`KEPT_UID` et `KEPT_GID`
permettent d'en choisir un autre). Si `./data` appartient à root et contient déjà des fichiers, KeptBox
refuse de démarrer : donnez-le au bon utilisateur avec `sudo chown -R`.

Avec Podman sans root (Fedora et systèmes similaires), ajoutez deux lignes au service `kept` : `:Z` à la fin
du volume (`- ./data:/data:Z`), sinon SELinux empêche le conteneur d'accéder à `./data` ; et
`userns_mode: keep-id`, pour que le serveur tourne sous votre identité et que les fichiers de `./data` restent
les vôtres plutôt que d'appartenir à un numéro connu uniquement de Podman. `podman-compose up -d` utilise le même fichier.

compose.yml monte aussi `/mnt` et `/media` de la machine, où Linux place les autres disques : si plusieurs
disques sont présents, la première page de configuration vous demande sur lequel mettre vos fichiers, et ils
sont placés dans un dossier `keptbox` sur ce disque (`./data` conserve un petit fichier qui pointe vers lui).
KeptBox doit pouvoir y écrire : donnez le dossier du disque à l'utilisateur sous lequel KeptBox tourne
(uid 1000 sauf si `KEPT_UID` indique autre chose). Avec SELinux (Fedora), le conteneur ne voit ces disques
qu'avec `security_opt: [label=disable]` sur le service `kept` ; ne mettez jamais `:Z` sur `/mnt`, ce qui
réétiquetterait tout le disque. Retirez ces deux lignes si vous préférez tout garder dans `./data`.

<!-- #endregion docker -->

### Sans Docker (systemd) {#without-docker-systemd}

<!-- #region systemd -->

Ces commandes téléchargent la dernière [version](https://github.com/keptbox/keptbox/releases/latest) pour votre
machine (PC ou Raspberry Pi 64 bits), vérifient son intégrité et l'enregistrent sous le nom `kept` :

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Ensuite, installez-le comme service, avec son propre utilisateur :

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> Le service écoute sur `127.0.0.1:8080`, prévu pour être placé derrière Tailscale ou un proxy inverse. Pour
> ouvrir KeptBox depuis d'autres appareils de votre réseau, passez `KEPT_LISTEN` à `:8080` : lancez
> `sudo systemctl edit keptbox`, ajoutez les deux lignes ci-dessous, puis redémarrez le service.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

Le service est isolé : il ne peut écrire que dans `/srv/kept`. Pour utiliser d'autres disques, consultez
[Les disques et le service systemd](#disks-and-the-systemd-service).

<!-- #endregion systemd -->

### Quel disque choisir {#which-disk}

<!-- #region which-disk -->

KeptBox garde tout dans un seul dossier : vos fichiers, leurs anciennes versions et la base de données. Par
défaut, il s'agit de `./data`, sur le disque depuis lequel le programme tourne. Si c'est un petit disque ou
une carte mémoire et qu'un disque plus grand est branché, mettez les données sur ce dernier. Cela préserve
aussi la carte de l'usure.

Pour déplacer un serveur existant vers le dossier `/mnt/hdd/keptbox`, arrêtez-le et lancez, avec Docker :

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

Ou avec le service systemd (le dossier ci-dessus doit appartenir à l'utilisateur `kept`, et le service doit
être [autorisé à y écrire](#disks-and-the-systemd-service)) :

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

La commande vérifie l'espace disponible, copie tout, compare chaque octet, et ne bascule qu'ensuite. Votre
commande de démarrage ne change pas : `./data` contient désormais un petit fichier qui pointe vers le nouvel
emplacement. L'ancienne copie reste en place jusqu'à ce que vous la supprimiez avec `kept move --remove-old`.
Sur un nouveau serveur doté de plusieurs disques, la première page de l'application web vous demande où
stocker les données, sauf si vous avez déjà indiqué le dossier avec `--data-dir` ou `KEPT_DATA_DIR`.
`KEPT_ASK_DISK=true` pose la question malgré tout, en partant du dossier indiqué : c'est ce que fait l'image
Docker, avec `/data` comme point de départ et les disques montés par compose.yml comme choix possibles.

| Système de fichiers | Recommandé ? | Ce qu'il faut savoir |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Oui, le meilleur choix | Propriétaires, permissions et journalisation |
| NTFS | Oui | Pratique pour un disque partagé avec Windows. Pas de propriétaires : toute personne pouvant se connecter à la machine peut lire les fichiers. Testé avec les deux pilotes Linux, `ntfs3` et `ntfs-3g` |
| exFAT | Seulement si nécessaire | Ni propriétaires ni journal : une coupure de courant ou un débranchement brusque peut l'endommager |
| FAT32 | Non | Ne peut pas contenir de fichier de plus de 4 Go |
| NFS, SMB et autres disques réseau | Non | La base de données ne peut pas s'y fier aux verrous, ce qui risque de l'endommager |

KeptBox teste le disque lui-même lorsqu'il ouvre la base de données. Si le disque ne supporte pas le mode
rapide, un mode plus lent est utilisé, et le journal le signale.

**Montez le disque au démarrage.** Ajoutez-le à `/etc/fstab` avec `nofail`, en utilisant `UUID=`, pour qu'il
garde toujours le même chemin. Si le disque est absent, KeptBox ne démarre pas et explique pourquoi. Il ne
crée pas un serveur vide à la place. Avec le service systemd, il réessaie régulièrement et démarre dès que le
disque est présent. Si le disque revient sous un autre chemin, lancez `kept move --found /new/path/keptbox`.

**Si le disque se déconnecte pendant que le serveur tourne**, rien n'est perdu. Les applications et la page
web indiquent que le disque est indisponible, rien n'est écrit sur le disque système, et tout refonctionne
dès le retour du disque.

**Un SSD pour la base de données et un disque dur pour les fichiers (facultatif).** Si vous n'avez qu'un disque ou si vous avez installé
tout KeptBox sur un seul grand disque, passez cette étape. Tout reste dans le dossier de données comme avant. Si vous avez les deux,
indiquez dans `KEPT_FAST_DIR` un dossier sur le SSD et redémarrez le serveur. Il y déplace sa base de données, puis les vignettes de vos photos.
Vos fichiers restent en place. KeptBox utilise alors le SSD pour afficher les listes, faire des recherches et parcourir les photos.
Le disque dur peut rester en veille jusqu'à ce que quelqu'un ouvre un fichier.

Avec Docker, dans `compose.yml` :

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

Avec le service systemd, créez le dossier et attribuez-le à l'utilisateur avec `sudo install -d -o kept -g kept /ssd/keptbox`,
puis lancez `sudo systemctl edit keptbox` et ajoutez :

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

Les vignettes occupent environ 0,5 Mo par photo, soit 5 Go pour 10 000 photos. Les copies quotidiennes de la base restent
avec vos fichiers. Ainsi, si un disque tombe en panne, vous ne perdez pas à la fois la base et ses copies.

- Les deux dossiers vont de pair. Pour une copie manuelle, arrêtez le serveur et copiez les deux dossiers. Pour faire tourner
  la copie en même temps que l'original, indiquez dans `KEPT_FAST_DIR` sa propre copie du dossier du SSD. KeptBox refuse de la démarrer avec la base d'origine.
- Si vous retirez ce réglage, la base reste sur le SSD. `KEPT_FAST_DIR=off` la ramène dans le dossier de données.
  Si vous indiquez un autre dossier, KeptBox y déplace la base.
- Si le dossier est absent, KeptBox ne démarre pas et explique pourquoi. Il ne repart pas avec une base vide.
- Avant de revenir à une version qui ne connaît pas ce réglage, démarrez KeptBox une fois avec `KEPT_FAST_DIR=off`.
- Si vous perdez le SSD, vos fichiers et les copies quotidiennes de la base sont sur l'autre disque. Arrêtez KeptBox, supprimez
  le fichier `.kept/fast` du dossier de données, puis copiez le fichier le plus récent de `.kept/backups` vers `.kept/db.sqlite`.
  Redémarrez en indiquant dans `KEPT_FAST_DIR` un dossier sur le nouveau SSD ou en retirant ce réglage. Vous retrouvez les comptes,
  les partages et les réglages du jour de la copie. Avec le PostgreSQL intégré à KeptBox, supprimez aussi `.kept/database` et créez
  le fichier à partir de la copie avec `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`. Vous pourrez à nouveau choisir PostgreSQL sur la page d'administration.

**Réunir plusieurs disques en un seul.** KeptBox n'utilise qu'un seul dossier : laissez Linux assembler les
disques avec LVM, btrfs ou ZFS. En miroir, un disque peut tomber en panne sans rien perdre, au prix de la
moitié de la capacité. Assemblés sans miroir, la perte d'un disque peut tout faire perdre. Un miroir ne
remplace pas une sauvegarde. `mergerfs` et les partages Unraid (`/mnt/user`) conviennent aux fichiers, mais pas à la
base de données. Si vous y stockez vos données, placez la base sur le disque de cache ou sur un SSD avec `KEPT_FAST_DIR`.

<!-- #endregion which-disk -->

## 2. Premiers pas {#_2-first-steps}

<!-- #region first-steps -->

1. Ouvrez l'adresse dans votre navigateur. La première visite vous demande de **créer le compte administrateur**, puis de choisir comment détecter les visages sur les photos (l'option adaptée à la mémoire du serveur est déjà sélectionnée).
2. Ajoutez les personnes qui doivent avoir accès dans *Paramètres → Compte → Administration → Personnes → Ajouter une personne*,
   avec une limite de stockage si vous le souhaitez. Personne ne peut s'inscrire librement.
3. Facultatif : ajoutez une **clé d'accès** (*Paramètres → Compte → Clés d'accès*) pour vous connecter avec votre
   empreinte ou votre téléphone. Cela nécessite HTTPS avec un nom de domaine : voir
   [Y accéder de l'extérieur](#3-reaching-it-from-outside).

Les fichiers que vous copiez dans `data/files/<username>/` par un autre moyen (gestionnaire de fichiers,
rsync, SMB) apparaissent en quelques secondes, tout comme ce qui est placé sur un disque ajouté. Lorsque le
dossier lui-même est un partage réseau (NFS, SMB), KeptBox recherche les modifications toutes les 15 minutes.

<!-- #endregion first-steps -->

## 3. Y accéder de l'extérieur {#_3-reaching-it-from-outside}

<!-- #region outside -->

Sur votre réseau local, une simple adresse `http://192.168.x.x:8080` fonctionne pour tout, sauf :

- **les clés d'accès** : les navigateurs ne les autorisent qu'avec un nom de domaine en HTTPS (ou `localhost`) ;
- **WebDAV depuis l'Explorateur Windows** : Windows n'envoie les mots de passe qu'en HTTPS.

Choisissez l'une de ces solutions pour accéder à KeptBox hors de chez vous et en HTTPS :

> [!NOTE]
> Dès qu'un navigateur a joint KeptBox en HTTPS, KeptBox lui demande (via HSTS, pour un an) de ne plus jamais
> utiliser `http://` en clair pour ce nom d'hôte. Repasser ce même nom d'hôte en HTTP par la suite ne
> fonctionnera plus dans ces navigateurs ; utilisez un autre nom (ou l'adresse IP) pour le HTTP en clair.
> Les autres noms de votre domaine ne sont pas concernés.

> [!WARNING]
> Chacune des méthodes ci-dessous définit `KEPT_TRUST_PROXY=true` : KeptBox fait alors confiance au proxy
> sur l'origine d'une requête. Ne laissez rien d'autre que le proxy le joindre :
> `ports: ["127.0.0.1:8080:8080"]` dans `compose.yml`, ou `KEPT_LISTEN=127.0.0.1:8080` sans Docker. S'il
> reste ouvert, n'importe qui sur le même réseau pourrait écrire cet en-tête lui-même et contourner le délai
> après des mots de passe erronés.
> Si votre téléphone utilise aussi directement l'adresse locale, le port doit rester ouvert sur votre réseau :
> tout dépend alors de qui se trouve sur ce réseau.

### Tailscale (le plus simple, privé) {#tailscale-simplest-private}

Seuls vos propres appareils peuvent y accéder, et aucun port n'est ouvert. Dans la console d'administration
Tailscale, activez MagicDNS et les certificats HTTPS, puis sur le serveur :

```sh
tailscale serve --bg 8080
```

KeptBox est maintenant accessible à `https://<machine>.<tailnet>.ts.net` depuis vos appareils, sur le port
HTTPS habituel : sans `:8080` dans l'adresse, et pas via l'IP Tailscale. (Avec un port, vous joignez le HTTP
en clair de KeptBox et le navigateur renvoie `ERR_SSL_PROTOCOL_ERROR`.) `tailscale serve status` affiche ce
qui est exposé. Définissez :

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (public, sans port ouvert) {#cloudflare-tunnel-public-no-open-ports}

Créez un tunnel vers `http://localhost:8080` avec `cloudflared` et attribuez-lui un nom d'hôte. Définissez
`KEPT_TRUST_PROXY=true` et `KEPT_PUBLIC_URL=https://your.hostname`.

> [!NOTE]
> Avec l'offre gratuite de Cloudflare, une requête ne peut pas dépasser 100 Mo. Les envois depuis
> l'application web ne sont pas touchés : ils sont découpés en morceaux de 32 Mo. En revanche, un envoi
> WebDAV de plus de 100 Mo échoue à travers le tunnel. Utilisez l'application web ou Tailscale pour ces fichiers.

### Votre propre domaine avec Caddy {#your-own-domain-with-caddy}

Caddy obtient et renouvelle le certificat tout seul. Faites pointer le DNS de votre domaine vers le serveur
et ouvrez les ports 80 et 443. Utilisez ensuite [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile) :

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Définissez `KEPT_TRUST_PROXY=true` et `KEPT_PUBLIC_URL=https://kept.example.com`.

### Votre propre domaine avec nginx {#your-own-domain-with-nginx}

Utilisez [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf). Les réglages par défaut de nginx ne
conviennent pas à un serveur de fichiers ; voici les lignes importantes de ce fichier :

| Réglage | Pourquoi |
|---|---|
| `client_max_body_size 0` | La limite par défaut (1 Mo) bloque presque tous les envois |
| `proxy_request_buffering off` | Les envois passent en flux continu au lieu d'être stockés d'abord sur le proxy |
| `proxy_buffering off` | Les mises à jour en direct et les téléchargements passent en flux continu |
| `proxy_read_timeout 1h` | Permet les envois longs et les connexions en direct qui restent ouvertes |
| `proxy_set_header Host $host` | Les clés d'accès et les liens ont besoin du vrai nom d'hôte |
| `proxy_set_header X-Forwarded-Proto $scheme` | Les cookies sécurisés et les clés d'accès doivent savoir que la connexion est en HTTPS |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox doit savoir d'où viennent les demandes pour limiter la fréquence des essais de mot de passe et savoir si le téléphone est à la maison ou à distance |

Définissez `KEPT_TRUST_PROXY=true` et `KEPT_PUBLIC_URL=https://kept.example.com`.

Les deux configurations ont été testées devant un serveur en fonctionnement : envois de 200 Mo (web et
WebDAV), mises à jour en direct, cookies sécurisés, clés d'accès et détection de la vraie adresse client
malgré un en-tête `X-Forwarded-For` falsifié.

<!-- #endregion outside -->

## 4. Connecter un gestionnaire de fichiers et rclone (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

Dans *Paramètres → Fichiers → Mots de passe d'application (WebDAV)*, créez un mot de passe pour chaque
appareil. Vous obtenez l'adresse du serveur (`https://…/dav/`), votre nom d'utilisateur et le mot de passe.
Le mot de passe de votre compte ne fonctionne pas pour WebDAV.

- **Windows :** Explorateur de fichiers → Ce PC → Connecter un lecteur réseau → « Se connecter à un site Web… ».
  HTTPS uniquement.
- **macOS :** Finder → Aller → Se connecter au serveur (⌘K).
- **Linux :** Dolphin : `webdavs://host/dav/` ; Nautilus, *Autres emplacements* : `davs://host/dav/`.
- **rclone :** `rclone config` → WebDAV → fournisseur **`owncloud`**. Avec ce fournisseur, les dates des
  fichiers sont conservées et les fichiers modifiés sont détectés de façon fiable. Avec « other », rclone ne
  compare que les tailles.

Supprimer un fichier via WebDAV le met à la corbeille, afin qu'une erreur d'un client reste réversible.

<!-- #endregion webdav -->

## 5. Sauvegardes {#_5-backups}

<!-- #region backups -->

Sauvegardez l'ensemble du dossier de données. Il contient vos fichiers (`files/`) et l'état de KeptBox
(`.kept/` : la base de données, les anciennes versions, la corbeille).

1. Faites une copie cohérente de la base de données, sans risque pendant que KeptBox tourne :
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   La commande affiche le chemin de la copie (dans `.kept/backups/`).
2. Copiez ensuite le dossier de données avec l'outil de sauvegarde de votre choix, par exemple restic :
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Comme les fichiers sont des fichiers ordinaires, vous pouvez aussi les restaurer séparément avec n'importe
quel outil. Pour tout restaurer : arrêtez KeptBox, remettez le dossier de données en place, puis remplacez
`.kept/db.sqlite` par la copie de l'étape 1 (avec `KEPT_FAST_DIR`, supprimez aussi `.kept/fast`). Sous PostgreSQL, la copie est un fichier `.keptdump.gz` :
importez-le dans une base vide avec `kept database copy --from <copy> --to postgres://…`.

<!-- #endregion backups -->

### Sauvegardes depuis l'application web {#backups-from-the-web-app}

<!-- #region backups-web -->

Un administrateur ajoute les destinations dans *Administration → Stockage et sauvegarde* : un autre
disque sur ce serveur, ou l'un des quelque 70 services cloud pris en charge par [rclone](https://rclone.org).
Chaque personne active ensuite sa propre sauvegarde dans *Paramètres → Fichiers → Sauvegarde* et choisit
l'emplacement. Les sauvegardes tournent chaque nuit à l'heure choisie par l'administrateur (03:00 par défaut,
à l'heure du serveur) et n'envoient que ce qui est nouveau ou modifié. La fenêtre Sauvegarde indique l'espace
disponible sur chaque emplacement et l'avancement des sauvegardes.

**Sur un disque**, la sauvegarde se compose de fichiers ordinaires, ouvrables sans KeptBox ; les fichiers
supprimés ou modifiés sont gardés pendant 30 jours. Le chiffrement est au choix. **Dans le cloud**, la
sauvegarde est toujours chiffrée, avec une phrase secrète connue de vous seul.

**Autres clouds.** Lancez `rclone config` une fois sur le serveur, sous l'utilisateur avec lequel KeptBox
tourne. Le service apparaît alors dans Administration → Stockage et sauvegarde → Un service cloud. rclone
dialogue directement avec le service, sans avoir à le monter comme disque. Si le serveur n'a pas de navigateur web, répondez `n`
quand rclone vous demande d'en utiliser un. Il vous indique alors la commande à lancer sur un ordinateur qui en a un.

**Avec Docker**, l'image contient déjà rclone. Dans le dossier qui contient `compose.yml`, lancez la commande suivante :

```sh
docker compose exec kept rclone config
```

Si vous avez démarré KeptBox autrement (CasaOS, Umbrel, `docker run`), lancez `docker exec -it <container> rclone config`.
Les réglages et les informations de connexion au service sont conservés dans `.kept/rclone` dans le dossier de données.
Vous les gardez même si vous changez d'image ou utilisez `kept move`.

Pour réutiliser vos réglages rclone, montez le **dossier** qui contient `rclone.conf` plutôt que le fichier seul,
puis indiquez où se trouve le fichier :

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

L'utilisateur sous lequel KeptBox tourne (uid 1000 sauf si `KEPT_UID` indique autre chose) doit pouvoir écrire dans ce dossier.
Chaque fois que rclone renouvelle l'autorisation d'accès, il remplace l'ancien fichier par un nouveau. Comme il ne peut pas
remplacer un fichier monté seul, les sauvegardes s'arrêteraient à l'expiration de l'autorisation.

**Récupérer des fichiers.** Dans la fenêtre Sauvegarde, choisissez Récupérer, puis une date. Les fichiers
reviennent dans un nouveau dossier dans Mes fichiers, sans toucher à ce qui s'y trouve déjà. Sur un nouveau
serveur ou après une réinstallation : ajoutez le même emplacement, ouvrez la fenêtre Sauvegarde, choisissez
Récupérer une ancienne sauvegarde et saisissez la phrase secrète. Une sauvegarde dans le cloud ne peut être
ouverte qu'avec sa phrase secrète : conservez-la ailleurs que sur ce serveur.
Une copie ordinaire sur disque n'en a pas besoin. Après une réinstallation, vous trouverez les fichiers dans le dossier `<your username>/files` du disque.
Vous pouvez les recopier à la main. KeptBox laisse ce dossier intact et crée la copie du nouveau compte à côté.

Une sauvegarde de vos fichiers ne contient ni les comptes, ni les partages, ni la corbeille, ni les anciennes
versions. Pour ceux-là, gardez aussi une copie de la base de données (`kept backup`).

<!-- #endregion backups-web -->

## 6. Mettre à jour et revenir en arrière {#_6-updating-and-rolling-back}

<!-- #region updating -->

KeptBox vérifie une fois par jour sur GitHub si une nouvelle version est disponible, sauf si vous l'avez
désactivé lors de la configuration ou sur la page Administration (ou au démarrage avec `KEPT_UPDATE_URL=off`).
Aucune information sur votre serveur n'est envoyée : GitHub voit seulement qu'un serveur a fait la demande,
et depuis quelle adresse. Un administrateur voit une nouvelle version sous forme d'une ligne discrète à côté
du numéro de version en bas de la barre latérale, et dans *Administration → Serveur → Mises à jour*. Seul un correctif
de sécurité apparaît sous forme de bandeau en haut de chaque page. Seule une version signée avec la clé
intégrée à KeptBox est acceptée.

Avec Docker, la mise à jour se fait en mettant à jour l'image, dans le dossier de `compose.yml` :

```sh
docker compose pull && docker compose up -d
```

Sans Docker, si l'utilisateur sous lequel KeptBox tourne a le droit de remplacer le programme, le bouton
**Mettre à jour maintenant** sur la page Administration l'installe après saisie de votre mot de passe et
redémarre KeptBox automatiquement. Avec le service systemd ci-dessus, ce n'est volontairement pas permis :
le programme appartient à root et le service ne peut écrire que ses données. La page affiche alors la
commande à lancer :

```sh
sudo kept update --check    # indique seulement si une version plus récente existe
sudo kept update
sudo systemctl restart keptbox
```

Une mise à jour peut sauter autant de versions que nécessaire. Avant de modifier la base de données, KeptBox
en enregistre une copie dans `.kept/backups/db-v<old version>-<time>.sqlite`. Une base écrite par une version
plus récente n'est jamais ouverte par une version plus ancienne : le serveur refuse alors de démarrer.

Pour revenir en arrière avec Docker : arrêtez KeptBox, copiez cette sauvegarde sur `.kept/db.sqlite`, puis
relancez l'image précédente.

`kept update` n'installe qu'une version plus récente. Le nouveau binaire est testé avant de remplacer
l'ancien, et l'ancien reste conservé à côté. La commande ne redémarre pas le serveur à votre place. `--from`
permet d'indiquer un autre manifeste, y compris un fichier local, pour un serveur sans accès à Internet.

Pour revenir en arrière sans Docker, arrêtez d'abord le serveur :

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # rend au service ce que root vient de remettre en place
sudo systemctl start keptbox
```

Si la nouvelle version a mis à niveau la base de données, la commande s'arrête et explique la situation.
Ajoutez `--restore-database` pour remettre la copie faite avant la mise à niveau : les comptes, partages et
réglages modifiés depuis reviennent aussi à cet état. Les appareils déconnectés restent déconnectés, les mots de passe d'application et les liens
supprimés restent inutilisables et les personnes retirées d'un dossier n'y ont toujours pas accès. Les mots de passe actuels restent valables.
Les photos placées depuis dans le dossier verrouillé retrouvent leur emplacement d'origine. Remettez-les dans le dossier verrouillé.
Les fichiers ajoutés depuis restent sur le disque et la prochaine analyse les retrouve. La base de données actuelle est gardée à côté sous le nom `.before-rollback-<time>`.

Si vous remettez en place une copie de la base de données à la main, vous retrouvez les appareils, les liens et les mots de passe
du jour de la copie. Vérifiez-les après le redémarrage.

Deux serveurs ne peuvent pas tourner sur le même dossier de données : le second refuse de démarrer.

<!-- #endregion updating -->

## 7. Réglages {#_7-settings}

<!-- #region settings -->

Tous les réglages ont des valeurs par défaut prêtes à l'emploi. Définissez-les par variables d'environnement
(ou lancez `kept serve -h` pour voir les options en ligne de commande).

Un interrupteur accepte `on` et `off`, ou `true`, `false`, `yes`, `no`, `1` et `0`. Le serveur indique au démarrage quel réglage il n'a pas pu lire et ce qu'il utilise à la place. Seuls les deux qui décident quand quelque chose est supprimé, `KEPT_TRASH_DAYS` et `KEPT_VERSION_DAYS`, bloquent le démarrage tant qu'ils ne sont pas un nombre.

| Variable | Valeur par défaut | Rôle |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (`/data` sous Docker) | Emplacement des fichiers et de l'état |
| `KEPT_FAST_DIR` | — | Dossier sur un disque rapide (SSD) pour la base de données et les vignettes. Les fichiers restent dans le dossier de données. Avec `off`, la base et les vignettes y retournent (voir [Quel disque choisir](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Adresse et port d'écoute |
| `KEPT_TRUST_PROXY` | `false` | Faire confiance aux en-têtes `X-Forwarded-*` d'un proxy inverse |
| `KEPT_PUBLIC_URL` | — | Adresse externe, p. ex. `https://kept.example.com` : considérée comme HTTPS pour les cookies et les clés d'accès |
| `KEPT_SCAN_INTERVAL` | `auto` | Tout parcourir pour détecter les changements faits hors de KeptBox. Avec `auto`, KeptBox parcourt tout une fois par jour. Toutes les 15 minutes, il parcourt seulement ce qu'il ne peut pas surveiller, à savoir les partages réseau et, quand quelqu'un utilise KeptBox, les ensembles de disques. Vous pouvez aussi indiquer une durée, comme `12h` (`0` = jamais) |
| `KEPT_WATCH` | `true` | Détecter en quelques secondes les changements dans le dossier de données et sur les disques ajoutés |
| `KEPT_PREVIEW_WORKERS` | jusqu'à 4, autant que de cœurs CPU ; avec moins de 4 Go de mémoire, la moitié des cœurs, entre 2 et 4 | Nombre de vignettes et de listes d'archives traitées en parallèle |
| `KEPT_VERSION_DAYS` | `90` | Conserver les anciennes versions de fichiers pendant ce nombre de jours (les 3 plus récentes sont toujours gardées ; `0` = sans limite) |
| `KEPT_TRASH_DAYS` | `30` | Supprimer les éléments dans la corbeille après ce nombre de jours (`0` = jamais) |
| `KEPT_DISKS` | — | Autres dossiers du serveur, affichés en lecture seule pour un compte, p. ex. `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (voir [Autres disques](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Emplacements où l'on peut choisir des disques et dossiers de sauvegarde dans l'application web |
| `KEPT_BACKUP_TARGETS` | — | Destinations proposées aux utilisateurs pour leurs sauvegardes chiffrées, p. ex. `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (voir [Sauvegarde](#backup)) |
| `KEPT_UPDATE_URL` | le manifeste des versions sur GitHub | Adresse consultée une fois par jour pour savoir si une nouvelle version existe. `off` : jamais. Les administrateurs peuvent aussi la désactiver dans l'application web |
| `KEPT_DROPBOX_APP_KEY` | — | Clé d'une application Dropbox, pour importer des fichiers depuis Dropbox (Paramètres, Importer des fichiers). Seulement la clé : la connexion utilise PKCE et la personne colle le code affiché par Dropbox, donc aucun secret ni adresse de redirection n'est nécessaire (ADR 0037). Enregistrez une application à portée limitée avec `files.content.read` et `files.metadata.read` |
| `KEPT_FACES` | activé si Python et OpenCV sont présents | `off` désactive la reconnaissance des visages dans les photos |
| `KEPT_DATABASE` | — | Vide : SQLite dans le dossier de données. Ou `postgres://user:password@host/name` (voir [PostgreSQL au lieu de SQLite](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | activé (Linux, x86-64) | `off` : ne télécharge pas ses propres versions de ffmpeg, Python ni OpenCV (voir [Visages](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | celui téléchargé, sinon `python3` | L'exécutable Python utilisé pour détecter les visages |
| `KEPT_FRAMES` | activé si ffmpeg/pdftoppm sont présents | `off` désactive les aperçus de vidéos et de PDF |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` ou `json` |

<!-- #endregion settings -->

### PostgreSQL au lieu de SQLite {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

SQLite, utilisé par défaut, ne demande rien et suffit largement pour une famille ou un petit bureau.
PostgreSQL convient lorsqu'il y a beaucoup de monde en même temps, ou si vous l'utilisez déjà.

**KeptBox s'en charge.** Lorsque PostgreSQL est installé, choisissez PostgreSQL pendant la configuration (ou
plus tard sur la page d'administration) et laissez « KeptBox s'en charge » sélectionné : vous n'avez rien à
saisir. KeptBox crée la base dans `.kept/postgres` à l'intérieur du dossier de données, la démarre et
l'arrête avec lui, et ne communique avec elle que par un socket dans un dossier qu'aucun autre utilisateur ne
peut ouvrir ; rien n'écoute sur le réseau. Elle est copiée chaque jour avec les autres sauvegardes de base de
données dans `.kept/backups/`. L'image Docker inclut PostgreSQL 17 ; sur une autre machine, installez-le via
le paquet du système (`sudo apt install postgresql` sur Debian et Ubuntu, `sudo dnf install postgresql-server`
sur Fedora), puis cliquez sur « Vérifier à nouveau ». KeptBox ne tourne pas en tant que root, et PostgreSQL
non plus : lancez KeptBox sous son propre utilisateur (ce que font le service systemd et l'image Docker). Ses
messages sont écrits dans `.kept/postgres.log`.

La base reste sur la version majeure de PostgreSQL avec laquelle elle a été créée : un système qui installe
une version plus récente garde l'ancienne à côté (c'est le cas de Debian et Ubuntu), sinon KeptBox indique au
démarrage de quelle version il a besoin. `KEPT_POSTGRES_BIN` précise le dossier des programmes PostgreSQL
s'ils se trouvent à un endroit inhabituel. Pour copier le dossier de données vers une autre machine, arrêtez
d'abord le serveur : un dossier de base copié en cours de fonctionnement n'est pas une sauvegarde (les copies
quotidiennes dans `.kept/backups/` en sont).

**Une instance déjà en place.** Si PostgreSQL tourne déjà et dispose de ses propres sauvegardes, ou si la
base doit résider sur une autre machine, créez pour KeptBox une base vide qui lui soit dédiée (l'assistant
préremplit le serveur lorsqu'une instance répond sur cette machine) :

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Sélectionnez-la ensuite dans l'application web : l'assistant pose la question avant le premier compte, en
expliquant l'usage de chaque option ; KeptBox teste l'adresse et l'enregistre dans `.kept/database` (lisible
uniquement par son utilisateur). Vous pouvez aussi la définir au lancement du serveur, ce qui a la priorité et
évite la question :

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

Les fichiers restent dans le dossier de données ; seuls les comptes, partages et réglages vont dans
PostgreSQL. Le dossier de données et sa base sont liés ensemble au premier démarrage : la base d'un autre
dossier, ou une base vide là où il y en avait déjà une, bloque le démarrage avec un message (`--new-data`
les relie à nouveau).

Passer de l'un à l'autre plus tard : sur la page d'administration, sous Serveur → Base de données, avec votre mot de
passe. Le serveur redémarre, copie tout sans accepter de requêtes, vérifie chaque table, et ne travaille avec
la copie qu'ensuite ; la base d'origine n'est pas modifiée (le fichier SQLite est placé dans `.kept/backups/`).
En cas d'échec, la base en cours reste active et la page d'administration explique pourquoi. Si `KEPT_DATABASE`
est défini, modifiez-le directement à cet endroit ; ou bien, serveur arrêté (la source n'est pas modifiée et
chaque table est vérifiée) :

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite vers PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL vers SQLite
```

Démarrez ensuite avec (ou sans) `KEPT_DATABASE` ; pour SQLite, placez le nouveau fichier à `.kept/db.sqlite`.
La recherche dans le contenu des fichiers est reconstruite à partir des fichiers au démarrage suivant. Les
sauvegardes avant mise à niveau, la copie quotidienne et `kept backup` produisent sous PostgreSQL des fichiers
`.keptdump.gz`, écrits directement par KeptBox (inutile d'avoir `pg_dump`).

<!-- #endregion postgres -->

### Visages et aperçus des vidéos et PDF {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

Vous n'avez rien à installer. Sur Linux en x86-64, KeptBox télécharge ce dont il a besoin une seule fois, au
premier démarrage, dans son dossier de données (`.kept/helpers`, environ 185 Mo à télécharger) : son propre
Python avec OpenCV et PDFium, ainsi que ffmpeg. Chaque fichier est vérifié par rapport à un SHA-256 inscrit
dans KeptBox (ADR 0041). En attendant, ou sans accès au réseau, tout le reste fonctionne normalement et il
réessaie chaque heure. L'image Docker les contient déjà.

Sur Raspberry Pi (arm64) sans Docker, rien n'est téléchargé : installez les paquets du système, puis
redémarrez KeptBox : `sudo apt install ffmpeg poppler-utils python3-opencv`.

L'assistant de configuration demande comment détecter les visages, et la page d'administration propose le même choix sous *Photos et recherche*, comme l'application Android sous Administration : *Désactivé*, *Léger (SFace)*, libre pour tout usage, environ 0,5 Go de mémoire pendant l'analyse des nouvelles photos, ou *Plus précis (ArcFace)*, qui distingue mieux les personnes, environ 1,2 Go et 174 Mo de plus à télécharger, et dont les poids sont réservés à un usage non commercial. L'option adaptée à la mémoire du serveur est déjà sélectionnée : Désactivé en dessous de 3 Go, Léger en dessous de 8 Go, ArcFace à partir de 8 Go. La mémoire est libérée 5 minutes après la dernière nouvelle photo.

`KEPT_HELPERS=off` désactive ce téléchargement ; KeptBox utilise alors ce qui est installé sur le système
(`ffmpeg`, `pdftoppm`, `python3` avec OpenCV 4.8 ou plus récent pour le meilleur détecteur de visages, 4.10 ou plus récent pour le texte), et
`KEPT_FACES_PYTHON` peut désigner un autre Python.

### Texte dans les photos {#text-in-photos}

Désactivé tant que vous ne l'activez pas : *Administration → Photos et recherche*. KeptBox lit alors ce qui est écrit sur les photos, comme les reçus, les panneaux et les captures d'écran, pour que la recherche les trouve. C'est lu sur votre serveur, avec le même Python et le même OpenCV que pour les visages ; `KEPT_FACES=off` laisse les deux de côté.

- Il télécharge 13 Mo une seule fois, depuis Hugging Face, vérifiés par rapport à un SHA-256 inscrit dans KeptBox.
- Il utilise de 0,4 à 0,7 Go de mémoire pendant la lecture, pas en même temps que les visages, et la rend ensuite.
- Une photo prend environ une seconde sur quatre processeurs, plus longtemps quand elle est pleine de texte : une grande bibliothèque prend des heures, ou des jours sur une petite machine. Celui qui utilise le serveur entre-temps passe en premier. Les nouvelles photos sont lues dès leur arrivée.
- Langues écrites en lettres latines uniquement. Le coffre-fort et le dossier verrouillé ne sont jamais lus.
- Désactivé à nouveau, plus rien n'est lu ; ce qui a été lu avant reste trouvé.

<!-- #endregion faces -->

### Autres disques {#other-disks}

<!-- #region disks -->

Le plus simple se passe dans l'application web : *Administration → Stockage et sauvegarde → Attacher un disque*. Vous
choisissez un dossier sous `/mnt`, `/media`, `/run/media` ou `/srv` (ajoutez-en d'autres avec
`KEPT_DISK_ROOTS`, séparés par `:`), sa présentation (un dossier partagé avec les fichiers du disque tels
quels, ou un dossier par personne), qui y a accès en lecture seule ou aussi en écriture, et une limite pour
ceux qui écrivent. Un tel disque conserve un dossier `.keptbox` à sa racine lorsqu'on y écrit : les envois en
cours et sa propre corbeille. Ses fichiers ne sont pas inclus dans la sauvegarde nocturne. Voir
[ADR 0044](adr/0044-disks-of-their-own.md). Les emplacements de sauvegarde se choisissent de la même façon.

Le disque principal est aussi dans la liste : le dossier personnel (`~`) de l'utilisateur sous lequel KeptBox tourne, sans les dossiers cachés. Vous pouvez aussi y créer un nouveau dossier.

Le disque sur lequel se trouvent les données de KeptBox lui-même peut lui aussi être attaché en entier, avec tout ce qu'il contient déjà. Le dossier qui contient les données est laissé de côté : il n'est pas affiché, et rien ne peut être créé, renommé ou supprimé à sa place. Un emplacement de sauvegarde ne peut toujours pas contenir le dossier de données, et aucun disque ne peut se trouver dedans.

#### Un serveur WebDAV ou un cloud comme disque {#a-webdav-server-or-a-cloud-as-a-disk}

Un disque est un dossier sur le serveur. Un serveur WebDAV, un autre KeptBox ou l'un des clouds que connaît [rclone](https://rclone.org) en devient un quand rclone le monte à cet endroit. Une fois, après avoir ajouté le distant avec `rclone config`, en tant qu'utilisateur sous lequel tourne KeptBox :

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Attachez ensuite `/mnt/remote` dans *Administration → Stockage et sauvegarde*. Tant que le montage est absent, le dossier est vide : le disque apparaît comme non connecté et rien de ce qu'il contient ne compte comme supprimé. Les changements faits de l'autre côté sont vus dans les 15 minutes, pas en quelques secondes, et les gros dossiers s'affichent plus lentement que sur un disque du serveur. Pour le monter à chaque démarrage, lancez le même `rclone mount` sans `--daemon` depuis un service systemd qui démarre avant KeptBox.

#### Les disques et le service systemd {#disks-and-the-systemd-service}

Le service ne peut écrire que dans `/srv/kept`. Autorisez chaque autre disque sur lequel il doit écrire, que
ce soit pour les données, pour un disque attaché ou pour les sauvegardes : lancez `sudo systemctl edit keptbox`,
ajoutez ces lignes avec le dossier de votre disque, puis redémarrez le service.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Disques déclarés dans les réglages {#disks-from-the-settings}

`KEPT_DISKS` affiche un dossier situé ailleurs, comme `/mnt/hdd/Photos`, en tant que dossier racine d'un
compte. Vous pouvez le parcourir, afficher des aperçus, télécharger et partager, et il ne compte pas dans le
quota. **Un disque déclaré ici est en lecture seule :** KeptBox n'y modifie jamais rien, donc l'envoi, le
renommage, le déplacement et la suppression y sont refusés. Les changements qu'y font d'autres programmes
apparaissent en quelques secondes. La première analyse lit chaque fichier pour
calculer son empreinte, ce qui peut prendre des heures sur un gros disque ; le disque reste utilisable
pendant ce temps. Si le disque n'est pas monté, son dossier reste listé et ses fichiers ne peuvent simplement
pas être ouverts jusqu'à son retour. Voir [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Sauvegarde {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` propose aux utilisateurs une destination de sauvegarde, dans
*Paramètres → Fichiers → Sauvegarde* : un dossier sur un autre disque, ou un service cloud via
[rclone](https://rclone.org). Sur un disque, la sauvegarde est une copie ordinaire de vos fichiers dans
`<target>/<username>/files/`, les fichiers supprimés ou modifiés étant gardés 30 jours dans `.deleted/` ; le
chiffrement est au choix. Dans le cloud, la sauvegarde est toujours chiffrée.

Pour le cloud, installez rclone sur le serveur (l'image Docker l'inclut déjà). Lancez une fois `rclone config` pour ajouter un stockage distant
(appelé ici `mycloud`) sous l'utilisateur avec lequel KeptBox tourne (avec Docker, `docker compose exec kept rclone config`), puis définissez
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`.

Pour restaurer une sauvegarde chiffrée, même sur une nouvelle machine, avec seulement la destination et la
phrase secrète :

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Si des fichiers sont endommagés ou manquants à l'emplacement de sauvegarde, la restauration se poursuit. Vous récupérez tous les autres fichiers.
À côté, `Not brought back.txt` liste les fichiers non récupérés. Pour éviter ces pertes, KeptBox relit quelques fichiers à chaque sauvegarde
et renvoie ceux qui manquent ou sont endommagés. La fenêtre Sauvegarde vous le signale.

Si l'emplacement refuse un fichier, KeptBox l'ignore et affiche son nom dans la fenêtre Sauvegarde. C'est le cas des fichiers de plus de 4 Go
sur un disque FAT32 ou, pour une copie ordinaire, des noms contenant un caractère comme `:` ou `?` sur un disque formaté
pour Windows (exFAT, FAT32). Une sauvegarde chiffrée accepte tous les noms.

La corbeille, les anciennes versions et les liens de partage ne font pas partie d'une sauvegarde. Voir
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Connexion à deux facteurs perdue {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

Si une personne a perdu à la fois son téléphone et ses codes de récupération : lancez
`kept reset-2fa <username>` sur le serveur (avec `--data-dir`, ou dans le conteneur).

<!-- #endregion lost-2fa -->

## 8. Dépannage {#_8-troubleshooting}

<!-- #region troubleshooting -->

**« le disque contenant les données est en lecture seule ».** Sur NTFS, Windows a peut-être laissé le disque
marqué comme en cours d'utilisation : désactivez le Démarrage rapide, éteignez complètement Windows, ou lancez
`chkdsk`. Sur ext4 et d'autres systèmes, Linux fait cela après des erreurs disque : vérifiez le disque avec
`fsck`.

**« la base de données est endommagée ».** Cela arrive en général après une coupure de courant. Vos fichiers
sont des fichiers ordinaires et ne sont pas touchés. Le message indique la copie quotidienne la plus récente
dans `.kept/backups` : copiez-la sur `.kept/db.sqlite` et supprimez les fichiers `-wal` et `-shm` à côté.
Sept copies quotidiennes sont conservées.
Tout revient à l'état du jour de la copie. Les appareils déconnectés depuis retrouvent leur accès. Les liens et les mots de passe d'application
supprimés depuis fonctionnent à nouveau, tout comme l'ancien mot de passe si vous l'avez changé depuis. Vérifiez ces accès.

**Le disque est complètement plein.** Vous pouvez toujours vous connecter : KeptBox garde 80 Mo en réserve
pour cela et les libère lorsque le disque se remplit. Supprimez des fichiers et videz la corbeille, et cette
réserve est aussitôt reconstituée.

- **« Les clés d'accès exigent d'ouvrir le serveur par son nom de domaine en HTTPS »** : vous utilisez une
  adresse IP ou du HTTP en clair. Choisissez l'une des méthodes de
  [Y accéder de l'extérieur](#3-reaching-it-from-outside).
- **Déconnecté juste après la connexion, derrière un proxy** : le proxy annonce du HTTPS alors que le
  navigateur utilise HTTP (ou inversement). Vérifiez `KEPT_PUBLIC_URL` et assurez-vous que le proxy envoie
  `X-Forwarded-Proto`.
- **L'application Android affiche Hors ligne après une réinstallation du serveur** : il s'agit désormais d'un autre serveur, et l'application n'envoie rien vers une adresse locale qu'elle ne connaît pas. Déconnectez-vous dans *Paramètres*, puis reconnectez-vous.
- **Les envois s'arrêtent à 1 Mo derrière nginx** : il manque `client_max_body_size 0`.
- **Les mises à jour en direct n'arrivent pas derrière nginx** : il manque `proxy_buffering off`.
- **« cannot watch every folder » dans le journal** : les très grandes arborescences atteignent la limite
  Linux du nombre de dossiers surveillés. Augmentez-la (`sudo sysctl fs.inotify.max_user_watches=1048576`) ;
  d'ici là, KeptBox y recherche les modifications toutes les 15 minutes.
- **« withholding removals » dans le journal** : beaucoup de fichiers ont disparu d'un coup, et KeptBox a
  refusé de les oublier au cas où le disque ne serait pas monté. Si vous les avez bien supprimés, l'analyse
  suivante une fois le stockage revenu le confirmera. Voir
  [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **« KeptBox n'a pas l'autorisation pour cela sur le disque du serveur »** : le fichier ou le dossier appartient à un
  autre utilisateur du serveur. Cela arrive quand un autre programme y dépose des fichiers, souvent un conteneur qui
  tourne en tant que root (un téléchargeur de musique, par exemple). Donnez-les à l'utilisateur sous lequel KeptBox
  tourne, l'uid 1000 avec Docker sauf si `KEPT_UID` indique autre chose :
  `sudo chown -R 1000:1000 /path/to/the/folder`. Pour que le problème ne revienne pas, faites tourner ce conteneur
  sous le même utilisateur (`user: "1000:1000"` dans son fichier compose, ou ses variables `PUID` et `PGID`).
- **Un disque dur qui ne se met jamais en veille** : quand personne ne s'en sert, KeptBox laisse les disques tranquilles,
  à part un parcours complet par jour. Si vous avez choisi un intervalle court pour `KEPT_SCAN_INTERVAL`, retirez ce réglage.
  Un ensemble de disques (partages Unraid, mergerfs) ne signale pas les changements. KeptBox le parcourt donc toutes les 15 minutes,
  mais seulement quand quelqu'un utilise KeptBox. Si toutes les modifications passent par cet ensemble ou par KeptBox, `KEPT_SCAN_INTERVAL=24h` suffit.
  La mise en veille se règle dans le système, par exemple avec `hdparm -S`. Une sauvegarde ou un autre programme peut aussi garder le disque éveillé.
- **Le disque dur se réveille à chaque ouverture de KeptBox**. La base de données se trouve sur ce disque. Si votre machine
  a un SSD, déplacez-y la base (`KEPT_FAST_DIR`, voir [Quel disque choisir](#which-disk)).
- **« Le serveur manque d'espace disque »** : les envois sont refusés tant qu'il resterait moins de 512 Mo
  de libres, afin que la base de données puisse toujours écrire.
- Consultez le journal avec `docker compose logs -f`, ou `journalctl -u keptbox -f`.

<!-- #endregion troubleshooting -->
