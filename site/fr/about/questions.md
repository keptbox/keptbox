# Questions

### Est-ce gratuit ? {#is-it-free}

Oui. KeptBox est un logiciel libre sous licence AGPL-3.0. Les fonctionnalités dont les gens ont besoin ne seront jamais payantes, et aucune fonctionnalité gratuite ne deviendra
payante. S'il vous est utile, vous pouvez [le soutenir](https://github.com/keptbox/keptbox#support-keptbox).

### Sur quels appareils KeptBox fonctionne-t-il ? {#which-devices-does-it-work-on}

Le serveur fonctionne sous Linux. Pour y accéder, vous avez le choix entre l'application web dans n'importe quel navigateur, l'application Android et un [programme pour Windows, macOS et Linux](/use/computer).

### Et sur un iPhone ? {#does-it-work-on-an-iphone}

Oui, dans le navigateur. Ouvrez l'adresse de votre serveur dans Safari. Vous y retrouvez vos fichiers, photos, albums et morceaux de musique. Vous pouvez aussi partager et envoyer des fichiers. Vos nouvelles photos ne sont pas encore
envoyées automatiquement au serveur. Il faut pour cela une application, prévue dans la [feuille de route](/about/roadmap). Sur Android, c'est déjà possible.

### C'est pour les photos ou pour les fichiers ? {#is-it-for-photos-or-for-files}

Les deux, au même endroit. Pour les photos, vous avez une chronologie, les personnes qui y figurent, une carte, des albums, des souvenirs, la recherche par mots visibles sur une photo et le nettoyage
des doublons. Pour les fichiers, vous avez des dossiers, la recherche dans les documents, les anciennes versions, le partage et WebDAV. [Tout ce que fait KeptBox](/start/features)

### Puis-je utiliser les photos et les fichiers que j'ai déjà ? {#can-it-use-the-photos-and-files-i-already-have}

Oui. Choisissez [Attacher un disque](/run/disks) ou copiez un dossier dans `files/<username>/`. Son contenu apparaît tel quel. KeptBox peut aussi
[importer vos fichiers](/use/bring-in) depuis un autre service. Avec Immich, vous retrouvez aussi vos albums, vos favoris et les noms des personnes.

### Mes fichiers sont-ils en sécurité ? {#is-it-safe-to-keep-my-files-in-it}

Vos fichiers restent de simples fichiers sur votre disque. Vous pouvez annuler une suppression ou un remplacement et même restaurer un dossier entier. Plus de 3 800 tests automatisés réussissent avant chaque
modification. On tente aussi délibérément de contourner le code qui protège les fichiers, les comptes et les liens. [Comment on le vérifie](/about/security)

Comme pour tout stockage, gardez une deuxième copie. KeptBox fait [une sauvegarde chaque nuit](/run/backups) si vous lui indiquez un emplacement.

### Puis-je continuer à utiliser le dossier avec d'autres programmes ? {#can-i-keep-using-the-folder-with-other-programs}

Oui. Modifiez les fichiers dans `files/<username>/` comme bon vous semble, et KeptBox suit. Les fichiers modifiés ainsi ne conservent toutefois pas d'anciennes versions, car KeptBox
ne voit la modification qu'après coup.

### Où peut-il fonctionner ? {#where-can-it-run}

Sur un serveur Linux doté d'un processeur 64 bits : Ubuntu, Debian, Fedora ou autre, sur un PC, un Raspberry Pi ou un serveur loué. Sur un NAS qui fait tourner
Docker et dispose d'un processeur 64 bits, l'image devrait aussi fonctionner.

### Fonctionne-t-il sans Internet ? {#does-it-work-without-the-internet}

Oui, chez vous tout fonctionne sur votre propre réseau. Seules les images de la carte nécessitent Internet.

### Plusieurs personnes peuvent-elles l'utiliser ? {#can-several-people-use-it}

Oui. Chacune dispose de son propre [compte](/run/people) avec ses fichiers, et vous pouvez [partager](/use/sharing) des dossiers et des albums.

### Que se passe-t-il quand le disque est plein ? {#what-happens-when-the-disk-is-full}

Les envois sont refusés juste avant que le disque ne soit complètement plein, afin que la base de données puisse encore être écrite et que vous puissiez toujours vous connecter et supprimer des éléments.

### Qui le développe ? {#who-makes-it}

Un ingénieur logiciel senior et Claude, une IA, en équipe. L'ingénieur décide de ce qu'est KeptBox et de son expérience d'utilisation, s'en sert chaque jour
sur un vrai serveur domestique et de vrais téléphones, teste chaque version et renvoie ce qui n'est pas assez bon. KeptBox est
le fruit de centaines de ces allers-retours.

Chaque changement doit passer tous les tests, et chaque décision est
[consignée avec ses raisons](https://github.com/keptbox/keptbox/tree/main/docs/adr), afin que vous puissiez juger le travail par vous-même.
