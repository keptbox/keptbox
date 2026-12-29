# Le coffre

Le coffre est destiné aux quelques fichiers que personne d'autre ne doit pouvoir lire, pas même la personne qui gère le serveur. Ils sont chiffrés dans votre
navigateur, sur votre téléphone ou sur votre ordinateur avant d'être envoyés. Le serveur ne voit ni leur nom ni leur contenu.

<Shot name="vault" alt="Le coffre, ouvert" />

## Le créer {#make-one}

1. Ouvrez **Coffre**. Dans un navigateur, cela nécessite l'adresse `https://` de votre serveur.
2. Choisissez un mot de passe d'au moins 10 caractères, différent de celui de votre compte.
3. **Enregistrez la clé de récupération.** Elle ne s'affiche qu'une seule fois et constitue le seul moyen d'accéder au coffre si vous oubliez le mot de passe. Conservez-la ailleurs que sur ce serveur.

Si vous perdez à la fois le mot de passe et la clé de récupération, les fichiers sont perdus à jamais. Personne ne pourra les ouvrir pour vous.

## L'utiliser {#use-it}

- Le coffre s'ouvre avec son mot de passe, ou avec une clé d'accès ou votre empreinte une fois cette option activée.
- Les photos et les films s'ouvrent dans le même lecteur que partout ailleurs. Dans l'application, un film se lit aussi dans une petite fenêtre ou en arrière-plan, et le téléphone indique alors seulement que quelque chose du coffre se lit, sans dire quoi.
- **Ce que vous y supprimez disparaît immédiatement.** Rien ne passe par la corbeille, où personne ne pourrait l'ouvrir.
- Déplacer un fichier dans le coffre le chiffre, puis supprime l'original et ses anciennes versions. Les copies antérieures, comme celles d'une sauvegarde, restent telles quelles : le fichier est protégé à partir de ce moment, pas rétroactivement.
- Dans un navigateur, vous pouvez faire glisser un dossier entier dans le coffre ouvert ou le choisir avec **Envoyer un dossier**. L'envoi s'est interrompu ? Ajoutez à nouveau le même dossier.
  Les fichiers déjà dans le coffre ne seront pas renvoyés.
- Un téléphone peut [sauvegarder des dossiers](/use/phone-backup) dans le coffre même lorsque celui-ci est verrouillé. Il peut y ajouter des fichiers, mais pas
  les lire. Un ordinateur peut faire de même avec [le programme de bureau](/use/computer#into-the-vault). Si vous perdez votre téléphone ou votre ordinateur, retirez-le de la
  liste sous **Appareils**. Si un appareil ne figure pas dans cette liste ou s'il est associé à un autre coffre que celui de votre serveur, il n'envoie rien tant que vous n'avez pas saisi
  le mot de passe du coffre sur cet appareil.
- Dans l'application, vous pouvez choisir que le coffre s'ouvre **uniquement dans l'application**. Un serveur compromis pourrait modifier la page web qui vous demande votre mot de passe ; l'application, elle, ne vient pas du serveur.

## Ce que le serveur voit encore {#what-the-server-still-sees}

Le nombre de fichiers, leur taille et la date de leur dernière modification.

## Comment il est protégé {#how-it-is-protected}

Chaque fichier possède sa propre clé et est chiffré avec AES-256-GCM. La clé qui ouvre tous les fichiers ne se déverrouille qu'avec le mot de passe de votre coffre (Argon2id) ou votre clé de récupération, et ces deux éléments restent avec vous. [La conception complète](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) et [notre propre examen](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) sont publics, afin que chacun puisse les vérifier.

Comme pour tout ce que vous ne pourriez pas remplacer, conservez une seconde copie de ce qui se trouve dans le coffre.
