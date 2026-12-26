<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Логотип KeptBox">

# KeptBox

### Ваши файлы — дома.

Ваше собственное личное облако для файлов, фотографий и резервных копий с телефона.<br>
Одна небольшая программа на вашем компьютере. Бесплатно и с открытым исходным кодом.

[![Последний релиз](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Лицензия: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Сервер: Go](https://img.shields.io/badge/server-Go-00add8)
![Приложения: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Поддержать](https://img.shields.io/badge/sponsor-♥-db61a2)](#поддержать-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · **Русский** ·
[العربية](README.ar.md)

*Это перевод; эталонной версией является английский README.*

**[Документация](https://keptbox.github.io/keptbox/ru/)** ·
[Быстрый старт](#запуск-за-минуту) ·
[Возможности](#возможности) ·
[Приложения](#приложения) ·
[Безопасность](#безопасность-которую-можно-проверить) ·
[План развития](#что-дальше) ·
[Поддержать](#поддержать-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Файлы и папки в веб-приложении">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 МБ</b><br>памяти в покое</td>
    <td align="center"><b>1 программа</b><br>без настройки БД</td>
    <td align="center"><b>10 языков</b><br>и мы рады новым</td>
    <td align="center"><b>2 000+ тестов</b><br>перед каждым изменением</td>
    <td align="center"><b>0</b><br>рекламы, трекеров, платных тарифов</td>
  </tr>
</table>

## Почему KeptBox

- 📱 **Телефон делает резервные копии сам.** Камера, WhatsApp и любые выбранные папки — в фоновом режиме, на ваш собственный диск.
- 🗂️ **Ваши файлы остаются обычными файлами.** Простые папки на вашем диске, открытые для любой программы. Перестанете пользоваться KeptBox — и всё останется на месте.
- 🪶 **Достаточно лёгкий даже для старого компьютера.** Около 60 МБ памяти в покое. Raspberry Pi 4 или сервера с 1 ГБ вполне хватит.
- ⏪ **Удалили по ошибке? Верните обратно.** Корзина, старые версии и Rewind, который возвращает целую папку к состоянию на более раннюю дату.
- 🔒 **По-настоящему приватно.** Ключи доступа (passkeys), двухфакторный вход и зашифрованное хранилище, которое не может прочитать даже ваш сервер.
- 👨‍👩‍👧 **Сделано для всей семьи.** Отдельный аккаунт и лимит места для каждого, общие папки и альбомы, а также ссылки с паролем и сроком действия.
- 🚚 **Переехать легко.** Перенесите всё из Nextcloud, ownCloud, Immich, Dropbox, Google Takeout или с NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="Страница «Фото» в веб-приложении KeptBox: лента семейных фотографий по датам"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Фотографии на карте"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Мои файлы"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Ссылка для обмена с паролем и сроком действия"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: ваши файлы такими, какими они были раньше"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="Зашифрованное хранилище, которое сервер не может прочитать"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Главный экран приложения Android: свободное место, последние фото и файлы">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Мои файлы на телефоне">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Страница резервного копирования в приложении">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Фотографии в приложении Android">
</p>

<p align="center"><sub>Библиотека вымышленной семьи. Фотографии взяты с Unsplash (см. <a href="#благодарности">Благодарности</a>).</sub></p>

## Запуск за минуту

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Откройте `http://<ваш сервер>:8080` и создайте аккаунт. Вот и всё: ваши файлы лежат в `./data/files/<username>/`.

Нет Docker или нужен доступ извне домашней сети? **[Документация](https://keptbox.github.io/keptbox/ru/)** шаг за шагом показывает каждый способ.

## Возможности

| | |
|---|---|
| **Файлы** | Загрузка файлов любого размера с докачкой, поиск по имени и внутри документов, избранное. PDF, Word, Excel, PowerPoint, видео, музыка и архивы открываются прямо в браузере. |
| **Фотографии** | По дате, на карте, в альбомах и по людям на снимках. Поиск находит слова, написанные на фото. Лица и слова распознаются на вашем собственном сервере, если включить эту функцию (для этого нужно больше памяти). |
| **Телефон** | Автоматическое резервное копирование, файлы для работы офлайн, заблокированная папка, зашифрованное хранилище, музыка и общий доступ — в приложении для Android. |
| **Общий доступ** | Ссылки с паролем и сроком действия, общие папки и альбомы для других пользователей, а также ссылки, по которым другие могут загружать файлы. |
| **Эксплуатация** | Несколько дисков, зашифрованное резервное копирование на второй диск, подписанные обновления, WebDAV для файлового менеджера и rclone. Внутри SQLite или PostgreSQL — на ваш выбор. |

## Приложения

| | |
|---|---|
| **Веб** | Всё доступно в любом браузере. Идёт вместе с сервером. |
| **Android** | APK доступен на странице [Релизы](https://github.com/keptbox/keptbox/releases/latest), а Obtainium автоматически обновляет приложение. Скоро в F-Droid и Google Play. |
| **Linux** | Держит папки на вашем компьютере такими же или только делает их резервную копию, с файлами по требованию: AppImage, .deb, .rpm и Arch на странице [Релизы](https://github.com/keptbox/keptbox/releases/latest). [Как установить](https://keptbox.github.io/keptbox/ru/use/computer) |
| **Windows** | Программа синхронизации и резервного копирования для Windows 10 и новее со значками состояния на файлах: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | Программа синхронизации и резервного копирования для macOS 13 и новее, Apple и Intel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iOS** | В разработке. Пока можно пользоваться веб-приложением. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Скачать на GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Установить через Obtainium" height="40"></a>
</p>

## Безопасность, которую можно проверить

- **Более 2 000 автоматических тестов** для сервера, веб-приложения и приложения Android запускаются перед каждым изменением.
- **Тесты тоже проверяются.** Код, защищающий файлы, аккаунты и общий доступ, намеренно ломают, чтобы убедиться, что тест это поймает.
- **Мы сами атакуем систему.** Для входа, общих ссылок, загрузок и зашифрованного хранилища есть тесты, пытающиеся пробить защиту, а в
  [письменных обзорах](../../docs/reviews/) описано, что было найдено и исправлено.
- **Обновления подписаны,** сначала копируют базу данных и никогда не трогают базу от более новой версии.
- **Ничего не скрыто.** [Модель угроз](../../docs/threat-model.md), [уроки из чужих утечек](../../docs/security-lessons.md)
  и [обоснование каждого решения](../../docs/adr/) находятся в этом репозитории.

Независимый аудит ещё не проводился — он есть в [плане развития](#что-дальше). Храните резервную копию, как и для любого хранилища: KeptBox делает её каждую ночь, если
указать ему место. Нашли уязвимость? См. [SECURITY.md](../../SECURITY.md).

## Помогите KeptBox заговорить на вашем языке

KeptBox говорит на английском, турецком, арабском, китайском, французском, немецком, японском, португальском, русском и испанском языках. Восемь из них
были переведены машинно, поэтому носитель языка сразу увидит, что может звучать естественнее. **Быть программистом не нужно:**
[вот как поправить фразу или добавить свой язык](https://keptbox.github.io/keptbox/ru/about/translating).

Что-то не работает или чего-то не хватает? [Сообщите о проблеме](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) или
[предложите идею](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Каждое обращение читается.

## Что дальше

Файлы по требованию на Windows · приложение для iOS · F-Droid и Google Play · независимый аудит безопасности ·
заметки в виде обычных файлов. По порядку и с возможностью высказать своё мнение: [план развития](https://keptbox.github.io/keptbox/ru/about/roadmap).

## Кто это делает

Один старший инженер-программист решает, чем является KeptBox и как он должен ощущаться, и каждый день пользуется им на реальном домашнем сервере и реальных телефонах. Каждое изменение проходит через одни и те же тесты и проверки — все они здесь, открытые для чтения и запуска.

Хотите собрать проект сами? С Go 1.27+, Node.js 24+ и pnpm команда `make build` соберёт `./bin/kept`. Чтобы внести изменения: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Поддержать KeptBox

KeptBox бесплатен и останется таким: никаких платных тарифов, рекламы и инвесторов. Если он вам полезен, вы можете помочь его развитию:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Угостить кофе" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Криптовалюта" height="36"></a>
</p>

Доверяйте только тем способам оплаты, которые перечислены в файле [docs/funding.md](../../docs/funding.md) в этом репозитории.

## Лицензия

- Код: [GNU AGPL v3](../../LICENSE). Пользуйтесь, изменяйте и разворачивайте свободно. Если вы распространяете его или
  предоставляете как сетевой сервис, публикуйте свои изменения под той же лицензией.
- Название и логотип KeptBox являются товарными знаками и не подпадают под лицензию на код:
  [TRADEMARK.md](../../TRADEMARK.md).
- Вклад в проект принимается на условиях [Соглашения о лицензировании вклада (CLA)](../../CLA.md).

## Благодарности

Фотографии на скриншотах и в промо-видео сделаны фотографами с
[Unsplash](https://unsplash.com) и загружены через [Lorem Picsum](https://picsum.photos). Автор каждого снимка
указан в [promo/dataset/photos.py](../../promo/dataset/photos.py) в создаваемом им файле `credits.txt`.
Как сделано видео: [promo/README.md](../../promo/README.md).
Спасибо им, а также проектам с открытым исходным кодом, на которых построен KeptBox: Go, SQLite, PostgreSQL,
Svelte, Flutter и библиотекам, перечисленным в `go.mod`, `package.json` и `pubspec.yaml`.
