# Ce qu'est KeptBox

KeptBox garde vos fichiers et vos photos sur une machine qui vous appartient : un vieux PC, un petit serveur ou un Raspberry Pi. Vous y
accédez depuis un navigateur, l'application Android ou un dossier de votre ordinateur, chez vous ou depuis tout autre endroit que vous autorisez.

<Shot name="files" alt="Un dossier de documents dans l'application web" />

## Ce que vous obtenez {#what-you-get}

- **Fichiers** : des dossiers, des envois de toute taille qui reprennent après une coupure, la recherche par nom et dans les documents, ainsi que
  l'aperçu des images, vidéos, musiques, PDF et fichiers Office dans le navigateur. [En savoir plus](/use/files)
- **Photos** : toutes vos photos par date, sur une carte, dans des albums et selon les personnes qui y figurent. La recherche retrouve les mots écrits sur une photo et *Nettoyage* repère les photos
  que vous avez en double. [Plus](/use/photos)
- **Sauvegarde du téléphone** : l'appareil photo et tout dossier de votre choix, en arrière-plan. [En savoir plus](/use/phone-backup)
- **Votre ordinateur** : un programme pour Windows, macOS et Linux synchronise vos dossiers ou les sauvegarde simplement. [Plus](/use/computer)
- **Musique** : vos morceaux par album et par artiste, sur le web et sur le téléphone. [Plus](/use/music)
- **Partage** : des liens avec mot de passe et date d'expiration, des dossiers et des albums partagés avec d'autres comptes. [En savoir plus](/use/sharing)
- **Un moyen de revenir en arrière** : une corbeille, les anciennes versions et Rewind, qui affiche vos fichiers tels qu'ils étaient à une date antérieure.
  [En savoir plus](/use/undo)

Découvrez aussi [tout ce que fait KeptBox](/start/features).

## Comment cela fonctionne {#how-it-works}

Le serveur est un seul programme, `kept`. L'application web et la base de données sont intégrées, vous n'avez donc rien d'autre à faire tourner. Vos
fichiers sont des fichiers ordinaires dans `files/<username>/`, dans son dossier de données. Les fichiers que vous y copiez autrement apparaissent
en quelques secondes.

## Ce qu'il vous faut {#what-you-need}

- Une machine qui reste allumée, sous Linux avec un processeur PC 64 bits ou ARM. Un Raspberry Pi 4 ou 1 Go de mémoire suffit.
- Un disque avec de la place pour vos fichiers, et un second pour en garder une copie.
- Une dizaine de minutes.

## Puis-je lui confier mes fichiers ? {#can-i-trust-it-with-my-files}

Il est utilisé chaque jour sur un vrai serveur domestique et de vrais téléphones, et plus de 3 800 tests automatisés réussissent avant chaque modification. Vos fichiers restent de simples fichiers sur votre disque, donc
rien n'est jamais verrouillé. Conservez une [sauvegarde](/run/backups), comme pour tout disque : KeptBox en crée une chaque nuit si vous lui indiquez un emplacement.
Comment il protège vos fichiers, et comment le vérifier vous-même : [Confidentialité et sécurité](/about/security). Quelque chose ne va pas ? [Dites-le-nous](/about/help).

Ensuite : [l'installer avec Docker](/start/docker), ou [sans Docker](/start/linux).
