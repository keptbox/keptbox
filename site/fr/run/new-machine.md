# Changer de machine

Tout ce que KeptBox connaît se trouve dans son dossier de données : fichiers, comptes, partages, versions et paramètres. Emportez ce dossier, et la nouvelle machine prend la suite de l'ancienne.

::: tip Juste un autre disque ?
Sur la même machine, `kept move` s'en charge pour vous et vérifie chaque octet : [Quel disque](/start/disk).
:::

## 1. Arrêtez l'ancien serveur {#_1-stop-the-old-server}

Ne copiez jamais le dossier d'un serveur en marche : sa base de données risquerait d'être copiée à moitié écrite.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Copiez le dossier de données {#_2-copy-the-data-folder}

Il s'agit de `./data` avec Docker et de `/srv/kept` avec le service systemd. S'il contient un fichier nommé `location`, vos données ont été déplacées vers un autre disque : ce fichier indique où, et c'est ce dossier-là que vous devez copier.

Sur la nouvelle machine, en remplaçant par vos propres noms dans l'adresse :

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

Attention au `/` à la fin des deux dossiers. Avec systemd, [installez KeptBox](/start/linux) sur la nouvelle machine avant cette étape, puis arrêtez-le. Le compte avec lequel vous vous connectez sur l'ancienne machine doit avoir le droit de lire le dossier.

## 3. Démarrez le nouveau serveur {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Utilisez la même version de KeptBox ou une version plus récente. Connectez-vous comme avant, avec le même mot de passe.

## 4. Mettez les adresses à jour {#_4-point-everything-to-it}

- Si l'adresse a changé, réglez `KEPT_PUBLIC_URL` sur la [nouvelle adresse](/start/outside) et modifiez l'adresse dans l'application en haut de *Paramètres*.
  Vous pouvez aussi vous reconnecter à la nouvelle adresse. Si vous utilisez le même compte, le téléphone garde ses fichiers et ne renvoie pas tout.
- Les clés d'accès sont liées à un nom d'hôte. S'il a changé, connectez-vous avec votre mot de passe et ajoutez-les de nouveau.
- Les liens que vous avez partagés auparavant ne fonctionnent que si l'adresse reste la même.

Gardez l'ancien dossier tant que vous n'avez pas ouvert quelques fichiers et photos sur la nouvelle machine.

::: warning Un seul à la fois
Ne continuez pas à utiliser les deux. Ils ne savent rien l'un de l'autre, et ce que vous ajoutez sur l'un manquera sur l'autre.
:::
