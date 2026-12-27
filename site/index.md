---
layout: home
title: Self-hosted files and photos, on your own server
titleTemplate: KeptBox
description: "KeptBox is a free, open-source, self-hosted home for your files and photos: one small server you own, a web app, an Android app with photo backup, and programs for Windows, macOS and Linux. An alternative to Nextcloud when files and photos are what you need."
home:
  badge: Free and open source
  title: Your files,
  accent: at home.
  lead: All your files and photos on a small server of your own. On the web, on your phone, on your computer, shared with the people you choose.
  actions:
    - icon: download
      text: Get started
      link: /start/docker
    - icon: smartphone
      text: Android app
      link: /download
    - icon: sparkles
      text: Let an AI set it up with you
      link: /start/ai
  webAlt: The My files page of the web app
  phoneAlt: The Home page of the Android app
  facts:
    - icon: scale
      text: Open source, free for good
    - icon: eye-off
      text: No ads, no tracking
    - icon: folder
      text: Plain files on your disk
    - icon: cpu
      text: Runs on a Raspberry Pi
  featuresTitle: Everything in one place, and the place is yours
  features:
    - icon: camera
      title: Photos, safe as you take them
      text: The Android app backs up the camera and the folders you choose, also while it is closed.
      link: /use/phone-backup
    - icon: image
      title: Every photo, easy to find
      text: By day, on a map, in albums, by the people in them and by the words written in them.
      link: /use/photos
    - icon: monitor
      title: On your computer too
      text: A program for Windows, macOS and Linux keeps your folders the same there, or only backs them up.
      link: /use/computer
    - icon: undo-2
      title: Mistakes can be undone
      text: A trash, old versions, and Rewind, which puts a whole folder back as it was.
      link: /use/undo
    - icon: users
      title: Made for a family
      text: An account for each person, folders and albums to share, links for everyone else.
      link: /use/sharing
    - icon: lock
      title: A vault for the private few
      text: Encrypted on your device before it is sent. Not even your server can read it.
      link: /use/vault
    - icon: disc-3
      title: Your music too
      text: By album and artist, with covers, a queue and a sleep timer. On the web, on the phone and offline.
      link: /use/music
    - icon: package
      title: Moving in is easy
      text: From Nextcloud, Immich, Google Takeout, Dropbox or a NAS, with dates and albums.
      link: /use/bring-in
    - icon: hard-drive
      title: Free to leave
      text: Every file is an ordinary file in an ordinary folder. Stop using KeptBox and all of it is still there.
      link: /about/leaving
  film:
    title: KeptBox in 72 seconds
    text: Real screens, a made-up family.
    play: Watch the film
  screensTitle: Have a look around
  android:
    title: On your phone, like any other app
    text: Your whole library in your pocket, and every new photo at home before you are.
    points:
      - Backs up the camera, WhatsApp and any other folder in the background
      - Keeps the files you choose on the phone, for when there is no connection
      - Opens with your fingerprint, if you like
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Download for Android
    how: How to install it
    link: /start/android
    scan: "On a computer? Scan this with your phone."
    photosAlt: Photos in the Android app
    backupAlt: The app's Backup page
  install:
    title: Running in a few minutes
    text: "One program, with the web app and the database inside. With Docker, this is all of it:"
    copy: Copy
    ways:
      - icon: container
        title: Docker
        text: The simplest way, on any Linux server.
        link: /start/docker
      - icon: terminal
        title: Linux and Raspberry Pi
        text: One file and a service, without Docker.
        link: /start/linux
      - icon: server
        title: CasaOS and others
        text: From the app page of your home server.
        link: /start/home-server
      - icon: sparkles
        title: With an AI beside you
        text: It asks, explains and guides you step by step.
        link: /start/ai
  trust:
    title: Built to be trusted with what matters
    text: One senior software engineer and an AI, working as a team. KeptBox is used every day on a real home server and real phones, and everything it does can be read and checked.
    numbers:
      - number: "3,800+"
        text: automated tests pass before every change
      - number: "2"
        text: full runs of the server's tests, on SQLite and on PostgreSQL
      - number: "110+"
        text: decisions written down with their reasons
      - number: "0"
        text: ads, trackers and accounts with us
  feedback:
    title: Something not right, or missing?
    text: Tell us. KeptBox gets better with every report, and you do not have to be technical to write one.
    actions:
      - icon: bug
        text: Report a problem
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Suggest an idea
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: What comes next
        link: /about/roadmap
  support:
    title: Free for everyone, carried by those who like it
    text: No ads and no investors. If KeptBox is useful to you, help it go on. A star or a good word counts as well.
    actions:
      - icon: heart
        text: Support KeptBox
        link: /about/support
      - icon: share-2
        text: Tell a friend
        link: /about/support#share-it
gallery:
  - name: my-files
    text: My files
  - name: phone-files
    text: My files on the phone
    phone: true
  - name: photos
    text: Every photo, by the day it was taken
  - name: map
    text: Photos on the map
  - name: share
    text: Sharing with a link or with people
  - name: phone-map
    text: The map on the phone
    phone: true
  - name: rewind
    text: "Rewind: your files as they were"
  - name: search
    text: Search, also inside documents
  - name: vault
    text: The vault, which the server cannot read
  - name: administration
    text: People, disks and backups
---
