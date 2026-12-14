---
description: Installez KeptBox sur CasaOS, ZimaOS, Portainer, Dockge et d’autres systèmes de serveur personnel, avec un seul fichier Compose.
---

# Sur un serveur à la maison

CasaOS, ZimaOS et les systèmes du même genre affichent une page d’applications pour votre serveur. Ils font tourner des applications Docker, donc KeptBox aussi.

## CasaOS et ZimaOS {#casaos-and-zimaos}

1. Ouvrez l’**App Store**, puis **Installation personnalisée**, et cliquez sur le bouton d’importation.
2. Collez ce fichier sous **Docker Compose** et validez :

<<< ../../../deploy/casaos/docker-compose.yml

3. Installez-le, puis ouvrez KeptBox depuis la page d’accueil.

Vos fichiers se trouvent dans `/DATA/AppData/keptbox/data/files/<username>/`. Pour les conserver sur un autre disque, modifiez avant l’installation la partie du volume qui précède le `:`, par exemple en remplaçant `/DATA/AppData/keptbox/data` par `/mnt/hdd/keptbox`.

::: tip Dans leur magasin d’applications
KeptBox n’est pas encore dans leurs magasins d’applications. Il y sera proposé après la première version.
:::

## Portainer, Dockge et autres {#portainer-dockge-and-others}

Tout système capable de lire un fichier Docker Compose peut faire tourner KeptBox. Créez une nouvelle stack et collez ce fichier :

<<< ../../../deploy/compose.yml

Le dossier `./data` se trouve alors à côté du fichier de la stack. Si vous voulez vos fichiers ailleurs, indiquez un chemin complet à la place.

Suivant : [Premiers pas](/start/first-steps).
