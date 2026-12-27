---
description: Installez KeptBox sur CasaOS, ZimaOS, umbrelOS, Portainer, Dockge et d’autres systèmes de serveur personnel.
---

# Sur un serveur à la maison

CasaOS, ZimaOS, umbrelOS et les systèmes du même genre affichent une page d’applications pour votre serveur. Ils font tourner des applications Docker, donc KeptBox aussi.

## CasaOS et ZimaOS {#casaos-and-zimaos}

1. Ouvrez l’**App Store**, puis **Installation personnalisée**, et cliquez sur le bouton d’importation.
2. Collez ce fichier sous **Docker Compose** et validez :

<<< ../../../deploy/casaos/docker-compose.yml

3. Installez-le, puis ouvrez KeptBox depuis la page d’accueil.

Vos fichiers se trouvent dans `/DATA/AppData/keptbox/data/files/<username>/`. Pour les conserver sur un autre disque, modifiez avant l’installation la partie du volume qui précède le `:`, par exemple en remplaçant `/DATA/AppData/keptbox/data` par `/mnt/hdd/keptbox`.

## umbrelOS {#umbrelos}

1. Ouvrez l’**App Store**, puis le menu **⋯** et **Community App Stores**.
2. Ajoutez cette adresse : `https://github.com/keptbox/umbrel-app-store`
3. Ouvrez la boutique KeptBox, installez KeptBox et créez le premier compte.

Sur votre Umbrel, vos fichiers se trouvent dans le dossier de données de l’application, sous `data/keptbox/files/<username>/`.

## Portainer, Dockge et autres {#portainer-dockge-and-others}

Tout système capable de lire un fichier Docker Compose peut faire tourner KeptBox. Créez une nouvelle stack et collez ce fichier :

<<< ../../../deploy/compose.yml

Le dossier `./data` se trouve alors à côté du fichier de la stack. Si vous voulez vos fichiers ailleurs, indiquez un chemin complet à la place.

Suivant : [Premiers pas](/start/first-steps).
