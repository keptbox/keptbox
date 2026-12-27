---
layout: home
title: Archivos y fotos en tu propio servidor
titleTemplate: KeptBox
description: "KeptBox es un hogar gratuito, de código abierto y autoalojado para tus archivos y fotos: un pequeño servidor propio, una aplicación web, una app de Android con copia de fotos y programas para Windows, macOS y Linux. Una alternativa a Nextcloud cuando lo que necesitas son archivos y fotos."
home:
  badge: Gratis y de código abierto
  title: Tus archivos,
  accent: en casa.
  lead: Todos tus archivos y fotos en un pequeño servidor tuyo. En la web, en tu teléfono, en tu ordenador y compartidos con quien tú elijas.
  actions:
    - icon: download
      text: Empezar
      link: /es/start/docker
    - icon: smartphone
      text: App de Android
      link: /es/download
    - icon: sparkles
      text: Configúralo con una IA
      link: /es/start/ai
  webAlt: La página Mis archivos de la aplicación web
  phoneAlt: La página Inicio de la aplicación de Android
  facts:
    - icon: scale
      text: Código abierto, gratis para siempre
    - icon: eye-off
      text: Sin anuncios ni rastreo
    - icon: folder
      text: Archivos normales en tu disco
    - icon: cpu
      text: Funciona en una Raspberry Pi
  featuresTitle: Todo en un solo lugar, y ese lugar es tuyo
  features:
    - icon: camera
      title: Tus fotos, a salvo nada más hacerlas
      text: La app de Android hace copia de la cámara y de las carpetas que elijas, incluso cuando está cerrada.
      link: /es/use/phone-backup
    - icon: image
      title: Cada foto, fácil de encontrar
      text: Por día, en un mapa, en álbumes, por las personas que salen en ellas y por las palabras escritas en ellas.
      link: /es/use/photos
    - icon: monitor
      title: También en tu ordenador
      text: Un programa para Windows, macOS y Linux mantiene tus carpetas iguales ahí, o solo hace copia de seguridad de ellas.
      link: /es/use/computer
    - icon: undo-2
      title: Los errores se pueden deshacer
      text: Una papelera, versiones anteriores y Rewind, que devuelve una carpeta entera a como estaba.
      link: /es/use/undo
    - icon: users
      title: Pensado para la familia
      text: Una cuenta para cada persona, carpetas y álbumes para compartir, y enlaces para los demás.
      link: /es/use/sharing
    - icon: lock
      title: Una caja fuerte para lo más privado
      text: Se cifra en tu dispositivo antes de enviarse. Ni siquiera tu servidor puede leerlo.
      link: /es/use/vault
    - icon: disc-3
      title: Tu música también
      text: Por álbum y artista, con carátulas, una cola y un temporizador de sueño. En la web, en el teléfono y sin conexión.
      link: /es/use/music
    - icon: package
      title: Mudarse es fácil
      text: Desde Nextcloud, Immich, Google Takeout, Dropbox o un NAS, con fechas y álbumes.
      link: /es/use/bring-in
    - icon: hard-drive
      title: Libre para irte cuando quieras
      text: Cada archivo es un archivo normal en una carpeta normal. Si dejas KeptBox, todo sigue ahí.
      link: /es/about/leaving
  film:
    title: KeptBox en 72 segundos
    text: Pantallas reales, una familia ficticia.
    play: Ver el vídeo
  screensTitle: Echa un vistazo
  android:
    title: En tu teléfono, como cualquier otra app
    text: Toda tu biblioteca en el bolsillo, y cada foto nueva en casa antes que tú.
    points:
      - Hace copia de la cámara, WhatsApp y cualquier otra carpeta en segundo plano
      - Guarda los archivos que elijas en el teléfono para cuando no tengas conexión
      - Se abre con tu huella, si quieres
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Descargar para Android
    how: Cómo instalarla
    link: /es/start/android
    scan: "¿En el ordenador? Escanéalo con tu teléfono."
    photosAlt: Fotos en la app de Android
    backupAlt: La página de copia de seguridad de la app
  install:
    title: En marcha en pocos minutos
    text: "Un solo programa, con la aplicación web y la base de datos dentro. Con Docker, esto es todo:"
    copy: Copiar
    ways:
      - icon: container
        title: Docker
        text: La forma más sencilla, en cualquier servidor Linux.
        link: /es/start/docker
      - icon: terminal
        title: Linux y Raspberry Pi
        text: Un archivo y un servicio, sin Docker.
        link: /es/start/linux
      - icon: server
        title: CasaOS y otros
        text: Desde la página de aplicaciones de tu servidor doméstico.
        link: /es/start/home-server
      - icon: sparkles
        title: Con una IA a tu lado
        text: Te pregunta, te explica y te guía paso a paso.
        link: /es/start/ai
  trust:
    title: Hecho para confiarle lo que importa
    text: Un ingeniero de software sénior y una IA trabajando en equipo. KeptBox se usa cada día en un servidor doméstico real y en teléfonos reales, y todo lo que hace se puede leer y comprobar.
    numbers:
      - number: "3,800+"
        text: pruebas automáticas superadas antes de cada cambio
      - number: "2"
        text: ejecuciones completas de las pruebas del servidor, en SQLite y en PostgreSQL
      - number: "110+"
        text: decisiones documentadas con sus motivos
      - number: "0"
        text: anuncios, rastreadores ni cuentas con nosotros
  feedback:
    title: "¿Algo no va bien o echas algo en falta?"
    text: Cuéntanoslo. KeptBox mejora con cada aviso, y no hace falta saber de tecnología para escribir uno.
    actions:
      - icon: bug
        text: Informar de un problema
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Proponer una idea
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: Qué viene después
        link: /es/about/roadmap
  support:
    title: Gratis para todos, sostenido por quienes lo disfrutan
    text: Sin anuncios y sin inversores. Si KeptBox te resulta útil, ayúdale a seguir adelante. Una estrella o una buena palabra también cuentan.
    actions:
      - icon: heart
        text: Apoyar a KeptBox
        link: /es/about/support
      - icon: share-2
        text: Cuéntaselo a alguien
        link: /es/about/support#share-it
gallery:
  - name: my-files
    text: Mis archivos
  - name: phone-files
    text: Mis archivos en el teléfono
    phone: true
  - name: photos
    text: Cada foto, según el día en que se hizo
  - name: map
    text: Fotos en el mapa
  - name: share
    text: Compartir con un enlace o con personas
  - name: phone-map
    text: El mapa en el teléfono
    phone: true
  - name: rewind
    text: "Rewind: tus archivos como estaban"
  - name: search
    text: Busca también dentro de los documentos
  - name: vault
    text: La caja fuerte, que el servidor no puede leer
  - name: administration
    text: Personas, discos y copias de seguridad
---
