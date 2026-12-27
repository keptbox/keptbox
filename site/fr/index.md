---
layout: home
title: Fichiers et photos auto-hébergés, sur votre propre serveur
titleTemplate: KeptBox
description: "KeptBox est un espace gratuit, libre et auto-hébergé pour vos fichiers et vos photos : un petit serveur à vous, une application web, une application Android avec sauvegarde des photos et des programmes pour Windows, macOS et Linux. Une alternative à Nextcloud quand vous n'avez besoin que de fichiers et de photos."
home:
  badge: Libre et open source
  title: Vos fichiers,
  accent: à la maison.
  lead: Tous vos fichiers et photos sur votre propre petit serveur. Retrouvez-les sur le web, sur votre téléphone ou sur votre ordinateur et partagez-les avec qui vous voulez.
  actions:
    - icon: download
      text: Commencer
      link: /fr/start/docker
    - icon: smartphone
      text: Application Android
      link: /fr/download
    - icon: sparkles
      text: Laisser une IA l'installer avec vous
      link: /fr/start/ai
  webAlt: La page Mes fichiers de l'application web
  phoneAlt: La page Accueil de l'application Android
  facts:
    - icon: scale
      text: Open source et gratuit pour toujours
    - icon: eye-off
      text: Sans pub, sans pistage
    - icon: folder
      text: De vrais fichiers sur votre disque
    - icon: cpu
      text: Tourne sur un Raspberry Pi
  featuresTitle: Tout au même endroit, et cet endroit est à vous
  features:
    - icon: camera
      title: Vos photos à l'abri dès la prise
      text: L'application Android sauvegarde l'appareil photo et les dossiers de votre choix, même fermée.
      link: /fr/use/phone-backup
    - icon: image
      title: Chaque photo retrouvée en un clin d'œil
      text: Par jour, sur une carte, dans des albums, par personne ou par les mots visibles sur la photo.
      link: /fr/use/photos
    - icon: monitor
      title: Sur votre ordinateur aussi
      text: Un programme pour Windows, macOS et Linux synchronise vos dossiers avec le serveur ou les sauvegarde simplement.
      link: /fr/use/computer
    - icon: undo-2
      title: Droit à l'erreur
      text: Une corbeille, d'anciennes versions et Rewind, qui remet tout un dossier dans son état d'avant.
      link: /fr/use/undo
    - icon: users
      title: Pensé pour la famille
      text: Un compte par personne, des dossiers et albums partagés, et des liens pour les autres.
      link: /fr/use/sharing
    - icon: lock
      title: Un coffre pour l'essentiel
      text: Chiffré sur votre appareil avant l'envoi. Même votre serveur ne peut pas le lire.
      link: /fr/use/vault
    - icon: disc-3
      title: Votre musique aussi
      text: Par album et par artiste, avec les pochettes, une file d'attente et un minuteur de sommeil. Sur le web, sur le téléphone et hors ligne.
      link: /fr/use/music
    - icon: package
      title: Passez facilement à KeptBox
      text: Importez vos fichiers depuis Nextcloud, Immich, Google Takeout, Dropbox ou un NAS en gardant les dates et les albums.
      link: /fr/use/bring-in
    - icon: hard-drive
      title: Libre de partir
      text: Chaque fichier reste un fichier ordinaire dans un dossier ordinaire. Quittez KeptBox, tout reste là.
      link: /fr/about/leaving
  film:
    title: KeptBox en 72 secondes
    text: De vrais écrans, une famille fictive.
    play: Voir la vidéo
  screensTitle: Jetez un œil
  android:
    title: Sur votre téléphone, comme n'importe quelle app
    text: Toute votre bibliothèque en poche, et chaque nouvelle photo déjà à la maison avant vous.
    points:
      - Sauvegarde l'appareil photo, WhatsApp et tout autre dossier en arrière-plan
      - Garde les fichiers de votre choix sur le téléphone, même hors ligne
      - S'ouvre avec votre empreinte, si vous le souhaitez
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Télécharger pour Android
    how: Comment l'installer
    link: /fr/start/android
    scan: "Sur ordinateur ? Scannez ceci avec votre téléphone."
    photosAlt: Photos dans l'application Android
    backupAlt: La page Sauvegarde de l'application
  install:
    title: Prêt en quelques minutes
    text: "Un seul programme, avec l'application web et la base de données intégrées. Avec Docker, il suffit de ceci :"
    copy: Copier
    ways:
      - icon: container
        title: Docker
        text: Le plus simple, sur n'importe quel serveur Linux.
        link: /fr/start/docker
      - icon: terminal
        title: Linux et Raspberry Pi
        text: Un fichier et un service, sans Docker.
        link: /fr/start/linux
      - icon: server
        title: CasaOS et autres
        text: Depuis la page d'applications de votre serveur domestique.
        link: /fr/start/home-server
      - icon: sparkles
        title: Avec une IA à vos côtés
        text: Elle pose les questions, explique et vous guide pas à pas.
        link: /fr/start/ai
  trust:
    title: Conçu pour mériter votre confiance
    text: Un ingénieur logiciel senior et une IA, en équipe. KeptBox tourne chaque jour sur un vrai serveur domestique et de vrais téléphones, et tout ce qu'il fait peut être lu et vérifié.
    numbers:
      - number: "3 800+"
        text: tests automatisés réussis avant chaque changement
      - number: "2"
        text: séries complètes de tests serveur, sur SQLite et sur PostgreSQL
      - number: "110+"
        text: décisions documentées avec leurs raisons
      - number: "0"
        text: pub, traceur ou compte chez nous
  feedback:
    title: Un souci, ou un manque ?
    text: Dites-le-nous. KeptBox progresse à chaque retour, nul besoin d'être technicien pour écrire.
    actions:
      - icon: bug
        text: Signaler un problème
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Proposer une idée
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: La suite du projet
        link: /fr/about/roadmap
  support:
    title: Gratuit pour tous, porté par ceux qui l'aiment
    text: Sans pub ni investisseurs. Si KeptBox vous est utile, aidez-le à continuer. Une étoile ou un mot gentil comptent aussi.
    actions:
      - icon: heart
        text: Soutenir KeptBox
        link: /fr/about/support
      - icon: share-2
        text: En parler autour de vous
        link: /fr/about/support#share-it
gallery:
  - name: my-files
    text: Mes fichiers
  - name: phone-files
    text: Mes fichiers sur le téléphone
    phone: true
  - name: photos
    text: Chaque photo, classée par jour
  - name: map
    text: Les photos sur la carte
  - name: share
    text: Partager par lien ou avec vos proches
  - name: phone-map
    text: La carte sur le téléphone
    phone: true
  - name: rewind
    text: "Rewind : vos fichiers tels qu'ils étaient"
  - name: search
    text: Rechercher, même dans les documents
  - name: vault
    text: Le coffre, illisible pour le serveur
  - name: administration
    text: Personnes, disques et sauvegardes
---
