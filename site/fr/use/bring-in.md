# Importer des fichiers

Dans *Paramètres → Fichiers → Importer des fichiers*, KeptBox récupère vos fichiers là où ils se trouvent actuellement. Tout arrive dans un nouveau dossier dans Mes fichiers, sans rien modifier à la source. L'importation se poursuit en arrière-plan : vous pouvez fermer la page.

<Shot name="bring-in" alt="Importer des fichiers : choisir leur emplacement" />

## Depuis Nextcloud, ownCloud ou un NAS {#from-nextcloud-owncloud-or-a-nas}

Saisissez son adresse WebDAV, telle qu'elle apparaît dans ses paramètres, ainsi que votre nom d'utilisateur et votre mot de passe. Ils ne servent qu'à cette importation et ne sont pas conservés.

## Depuis Google {#from-google}

1. Sur [takeout.google.com](https://takeout.google.com), choisissez Drive et Google Photos au format `.zip`.
2. Une fois les fichiers zip prêts, téléchargez-les puis envoyez-les dans Mes fichiers.
3. Sélectionnez-en un dans *Importer des fichiers*. Les photos conservent leur date de prise de vue.

## Depuis Immich {#from-immich}

Saisissez l'adresse à laquelle vous ouvrez Immich ainsi qu'une clé API : dans Immich, sous *Account settings → API keys → New API key*. La clé doit pouvoir lire les médias, les albums et l'utilisateur, et télécharger les médias ; elle est utilisée pour cet import seulement et n'est pas conservée. Si Immich tourne sur le même serveur que KeptBox, utilisez son adresse réseau (par exemple `http://192.168.1.20:2283`), pas `localhost`.

Les photos et vidéos arrivent dans un dossier nommé *From Immich*, un dossier par année, avec la date de prise de vue. Les albums deviennent des albums portant les mêmes noms, et les favoris restent des favoris. Les éléments archivés sont aussi importés ; ceux de la corbeille et le dossier verrouillé ne le sont pas. Relancez plus tard et seules les nouveautés seront importées : ce qui est déjà présent, avec le même nom et la même taille, n'est pas importé deux fois.

Les personnes que vous avez nommées dans Immich retrouvent les mêmes noms dans *Personnes*, une fois que KeptBox a détecté leurs visages. Celles masquées dans Immich ne sont pas reprises.

## Depuis Dropbox {#from-dropbox}

Cette option n'apparaît que si la personne qui gère le serveur a configuré une [clé d'application Dropbox](/run/settings). Ouvrez Dropbox depuis la fenêtre, autorisez KeptBox et collez le code affiché.

## Depuis un disque {#from-a-disk}

Pour un grand nombre de fichiers, le plus rapide est de les copier directement sur le serveur dans `files/<username>/`, à l'intérieur du dossier de données. Ils apparaîtront d'eux-mêmes. S'ils doivent rester sur leur propre disque, [connectez-le](/run/disks).
