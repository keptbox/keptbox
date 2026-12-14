# Questions

### Est-ce gratuit ? {#is-it-free}

Oui. KeptBox est un logiciel libre sous licence AGPL-3.0. Les fonctionnalités dont les gens ont besoin ne seront jamais payantes, et aucune fonctionnalité gratuite ne deviendra
payante. S'il vous est utile, vous pouvez [le soutenir](https://github.com/keptbox/keptbox#support-keptbox).

### Y a-t-il une application pour iPhone ? Pour mon ordinateur ? {#is-there-an-app-for-iphone-for-my-computer}

Pas encore. Sur iPhone, utilisez l'application web dans le navigateur. Sur ordinateur, utilisez l'application web, ou accédez à vos fichiers comme à un
[lecteur réseau](/use/webdav). Un logiciel de bureau et une application iOS figurent sur la
[feuille de route](/about/roadmap).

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
sur un vrai serveur domestique et de vrais téléphones, teste chaque version et renvoie ce qui n'est pas assez bon. Claude écrit la majeure partie du code. KeptBox est
le fruit de centaines de ces allers-retours.

Chaque changement doit passer tous les tests, et chaque décision est
[consignée avec ses raisons](https://github.com/keptbox/keptbox/tree/main/docs/adr), afin que vous puissiez juger le travail par vous-même.
