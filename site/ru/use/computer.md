---
description: "Поддерживайте папки на вашем компьютере с Windows, macOS или Linux такими же, как на вашем сервере KeptBox: установите настольную программу, выберите папки, загружайте файлы по запросу."
---

# На вашем компьютере

Настольная программа поддерживает папки на вашем компьютере в том же состоянии, что и на сервере, в обе стороны. Она предназначена для Windows и Linux — ПК с процессором Intel или AMD — и для Mac. Также есть веб-приложение и ваши файлы в виде [сетевого диска](/use/webdav).

<Shot name="computer" alt="Программа для компьютера, пока она синхронизирует файлы" />

## Установка на Windows {#install-it-on-windows}

Для Windows 10 и новее.

1. Скачайте [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) и откройте его.
2. Windows пока не знает этот установщик и покажет «Система Windows защитила ваш компьютер». Нажмите **Подробнее**, затем **Выполнить в любом случае**.
3. KeptBox установится для вашей учётной записи и откроется. Права администратора не нужны.

## Установка на Mac {#install-it-on-a-mac}

Для macOS 13 и новее, на Mac с процессором Apple или Intel.

1. Скачайте [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg), откройте его и перетащите **KeptBox** в **Программы** (**Applications**).
2. Откройте KeptBox из «Программ». macOS пока не знает его и сообщит, что он не был открыт. Нажмите **Готово**, не *Переместить в корзину*.
3. Откройте **Системные настройки → Конфиденциальность и безопасность**, прокрутите до *«KeptBox» заблокирован* и нажмите **Всё равно открыть**. Это нужно сделать только один раз.

## Установка на Linux {#install-it}

| Ваша система | Файл | Как |
|---|---|---|
| Любой Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Сделайте файл исполняемым и откройте его |
| Debian 12, Ubuntu 22.04, Mint 21 и новее | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 и новее | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**AppImage** — это один файл, который работает без установки. Положите его туда, где он сможет остаться, например в папку *Applications* в вашей домашней папке. Щёлкните по нему правой кнопкой мыши, откройте свойства и разрешите запуск как программы (или выполните `chmod +x KeptBox-x86_64.AppImage`), затем дважды щёлкните по нему. Он добавляет себя в меню. Он пишет, что отсутствует FUSE? Установите `fuse3` или запустите его с `--appimage-extract-and-run`.

## Запуск {#start}

1. Откройте KeptBox и войдите, указав адрес вашего сервера и вашу учётную запись.
2. Выберите, что синхронизировать: все ваши файлы или некоторые папки.
3. Закройте окно. KeptBox продолжит работать в трее рядом с часами (на Mac — в строке меню). Теперь он будет запускаться вместе с компьютером; это можно выключить в настройках.

**На сервере несколько дисков?** Выберите в разделе **Disk on the server**, куда пойдёт папка. Пока диск не подключён, его папка ждёт, и ничего не удаляется ни с одной из сторон.

То, что вы меняете на компьютере, примерно через две секунды оказывается на сервере, и наоборот. В разделе **Folders** можно исключить подпапки: они остаются на сервере и не занимают здесь места.

**Files on demand** (Linux) показывает все файлы и скачивает файл, когда вы его открываете. Для работы нужен `fuse3`. Включите её при добавлении папки или позже в разделе **Folders**.

## В вашем файловом менеджере {#in-your-file-manager}

**На Windows и на Mac** в настройках есть два переключателя:

- **Status icons on files**: зелёная галочка — файл на сервере, синие стрелки — в пути туда, красный значок — не удалось сохранить. На Mac macOS один раз спросит разрешение в «Системных настройках»; в контекстном меню тоже есть пункт KeptBox. На Windows один раз подтверждает администратор. Если значки не появились, выйдите из системы и войдите снова.
- **Show like a disk**: ваши папки KeptBox слева в Проводнике и в «Этот компьютер», или в боковой панели Finder.

**В Dolphin**, файловом менеджере KDE, каждый файл показывает, есть ли он на сервере, а при щелчке правой кнопкой мыши открывается меню KeptBox. Включите это в разделе **Settings → Show in Dolphin**. Нужен KDE Plasma 6.

## Новые версии {#new-versions}

Раз в день KeptBox проверяет на GitHub наличие новой версии и показывает её в своём окне. Это можно отключить в настройках или нажать там **Look now**. Ничего не устанавливается само:

- AppImage заменяется при нажатии **Install** после проверки его подписи. Затем нажмите **Start again**.
- На Windows, на Mac и для пакета **Download** открывает страницу релиза. Установите новый так же, как первый.

## Удаление {#remove-it}

На Windows: **Параметры → Приложения → Установленные приложения → KeptBox → Удалить**.

На Mac: выключите **Start with the computer** и **Show like a disk** в настройках, закройте KeptBox из строки меню и перетащите его из «Программ» в корзину.

На Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` или `sudo pacman -R keptbox-desktop`. Удалите AppImage. Ваши синхронизированные папки остаются как есть — на компьютере и на сервере. Настройки находятся в `~/.config/KeptBox`, на Windows — в `%AppData%\KeptBox`, на Mac — в `~/Library/Application Support/KeptBox`.
