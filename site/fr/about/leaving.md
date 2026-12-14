# Comment partir

Vous devez pouvoir arrêter d'utiliser KeptBox du jour au lendemain sans rien perdre. Il n'y a rien à résilier.

## Vos fichiers sont déjà là {#your-files-are-already-there}

Ce sont des fichiers ordinaires dans des dossiers ordinaires, avec leurs propres noms, dans `files/<username>/` au sein du dossier de données. Arrêtez KeptBox et copiez
ce dossier où vous voulez. Aucun programme n'est nécessaire pour le lire.

## Sans accès au serveur {#without-access-to-the-server}

*Paramètres → Fichiers → Exporter tous mes fichiers* vous permet de tout récupérer dans un seul zip.

## Ce qui ne suit pas {#what-does-not-come-along}

- **Le coffre.** Ses fichiers sont chiffrés sur le disque ; sortez-les d'abord : sélectionnez-les dans le coffre, puis téléchargez-les ou choisissez
  **Déplacer vers Mes fichiers**.
- **Les albums, les noms de personnes, les partages et les liens** se trouvent dans la base de données, pas dans les fichiers. Les photos d'un album restent dans leurs dossiers.
- **Les anciennes versions et la corbeille** se trouvent dans `.kept/` dans le dossier de données, sous des noms que seul KeptBox connaît. Restaurez ce dont vous avez encore besoin.

## Le supprimer {#removing-it}

Avec Docker, exécutez `docker compose down` là où se trouve `compose.yml`. Avec systemd, exécutez `sudo systemctl disable --now keptbox`. Ni l'un ni l'autre ne touche au
dossier de données. Supprimez-le vous-même, une fois sûr d'avoir bien récupéré vos fichiers.
