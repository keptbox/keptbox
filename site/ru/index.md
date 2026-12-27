---
layout: home
title: Свои файлы и фото — на собственном сервере
titleTemplate: KeptBox
description: "KeptBox — бесплатное хранилище с открытым кодом для ваших файлов и фото. Небольшой сервер у вас дома, веб-приложение, приложение для Android с резервным копированием фото и программы для Windows, macOS и Linux. Альтернатива Nextcloud, когда нужны именно файлы и фото."
home:
  badge: Бесплатно и с открытым кодом
  title: Ваши файлы —
  accent: дома.
  lead: Все ваши файлы и фото на собственном небольшом сервере. Открывайте их в браузере, на телефоне и на компьютере и делитесь с кем хотите.
  actions:
    - icon: download
      text: Начать
      link: /ru/start/docker
    - icon: smartphone
      text: Приложение для Android
      link: /ru/download
    - icon: sparkles
      text: Настроить вместе с ИИ
      link: /ru/start/ai
  webAlt: Страница Мои файлы в веб-приложении
  phoneAlt: Страница «Главная» в приложении для Android
  facts:
    - icon: scale
      text: Открытый код, бесплатно навсегда
    - icon: eye-off
      text: Без рекламы и слежки
    - icon: folder
      text: Обычные файлы на вашем диске
    - icon: cpu
      text: Работает на Raspberry Pi
  featuresTitle: Всё в одном месте — и это место ваше
  features:
    - icon: camera
      title: Фото под защитой сразу после съёмки
      text: Приложение для Android сохраняет снимки с камеры и выбранные папки — даже когда оно закрыто.
      link: /ru/use/phone-backup
    - icon: image
      title: Любое фото легко найти
      text: По дням, на карте, в альбомах, по людям и тексту на снимках.
      link: /ru/use/photos
    - icon: monitor
      title: И на компьютере
      text: Программа для Windows, macOS и Linux синхронизирует папки с сервером или просто делает резервные копии.
      link: /ru/use/computer
    - icon: undo-2
      title: Ошибки можно исправить
      text: Корзина, старые версии и Rewind, который возвращает всю папку в прежнее состояние.
      link: /ru/use/undo
    - icon: users
      title: Сделано для семьи
      text: Учётная запись для каждого, общие папки и альбомы для своих, ссылки — для остальных.
      link: /ru/use/sharing
    - icon: lock
      title: Сейф для самого личного
      text: Шифруется на вашем устройстве ещё до отправки. Прочитать не сможет даже ваш сервер.
      link: /ru/use/vault
    - icon: disc-3
      title: И ваша музыка
      text: По альбомам и исполнителям, с обложками, очередью воспроизведения и таймером сна. В браузере, на телефоне и офлайн.
      link: /ru/use/music
    - icon: package
      title: Переехать легко
      text: Из Nextcloud, Immich, Google Takeout, Dropbox или с NAS, с сохранением дат и альбомов.
      link: /ru/use/bring-in
    - icon: hard-drive
      title: Свобода уйти в любой момент
      text: Каждый файл — это обычный файл в обычной папке. Если перестанете пользоваться KeptBox, всё останется на месте.
      link: /ru/about/leaving
  film:
    title: KeptBox за 72 секунды
    text: Настоящие экраны, выдуманная семья.
    play: Смотреть ролик
  screensTitle: Загляните внутрь
  android:
    title: На телефоне — как обычное приложение
    text: Вся ваша библиотека в кармане, а каждое новое фото оказывается дома раньше вас.
    points:
      - Сохраняет в фоне камеру, WhatsApp и любые другие папки
      - Хранит выбранные файлы на телефоне, чтобы они были доступны без сети
      - Открывается по отпечатку пальца, если хотите
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Скачать для Android
    how: Как установить
    link: /ru/start/android
    scan: "Вы за компьютером? Отсканируйте телефоном."
    photosAlt: Раздел «Фото» в приложении для Android
    backupAlt: Страница резервного копирования в приложении
  install:
    title: Запуск за пару минут
    text: "Одна программа, внутри которой уже есть и веб-приложение, и база данных. В Docker достаточно вот этого:"
    copy: Копировать
    ways:
      - icon: container
        title: Docker
        text: Самый простой способ на любом Linux-сервере.
        link: /ru/start/docker
      - icon: terminal
        title: Linux и Raspberry Pi
        text: Один файл и служба, без Docker.
        link: /ru/start/linux
      - icon: server
        title: CasaOS и другие
        text: Со страницы приложений вашего домашнего сервера.
        link: /ru/start/home-server
      - icon: sparkles
        title: С ИИ-помощником
        text: Он спросит, объяснит и проведёт шаг за шагом.
        link: /ru/start/ai
  trust:
    title: Создано так, чтобы можно было доверить самое важное
    text: Один старший разработчик и ИИ работают как команда. KeptBox каждый день работает на настоящем домашнем сервере и обычных телефонах, а весь его код можно прочитать и проверить.
    numbers:
      - number: "3,800+"
        text: автотестов проходят перед каждым изменением
      - number: "2"
        text: полных прогона серверных тестов — на SQLite и на PostgreSQL
      - number: "110+"
        text: зафиксированных решений с подробным обоснованием
      - number: "0"
        text: рекламы, трекеров и учётных записей у нас
  feedback:
    title: Что-то работает не так или чего-то не хватает?
    text: Напишите нам. С каждым отзывом KeptBox становится лучше, и для этого вовсе не нужно быть специалистом.
    actions:
      - icon: bug
        text: Сообщить о проблеме
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Предложить идею
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: Что дальше в планах
        link: /ru/about/roadmap
  support:
    title: Бесплатно для всех, при поддержке тех, кому нравится
    text: Без рекламы и инвесторов. Если KeptBox вам полезен, помогите проекту развиваться. Звёздочка или доброе слово тоже важны.
    actions:
      - icon: heart
        text: Поддержать KeptBox
        link: /ru/about/support
      - icon: share-2
        text: Рассказать другу
        link: /ru/about/support#share-it
gallery:
  - name: my-files
    text: Мои файлы
  - name: phone-files
    text: Мои файлы на телефоне
    phone: true
  - name: photos
    text: Все фото по дням съёмки
  - name: map
    text: Фото на карте
  - name: share
    text: Доступ по ссылке или для близких
  - name: phone-map
    text: Карта на телефоне
    phone: true
  - name: rewind
    text: "Rewind: ваши файлы такими, какими они были"
  - name: search
    text: Поиск, в том числе внутри документов
  - name: vault
    text: Сейф, содержимое которого не может прочитать даже сервер
  - name: administration
    text: Люди, диски и резервные копии
---
