---
description: Установите KeptBox на CasaOS, ZimaOS, umbrelOS, Portainer, Dockge и другие системы для домашних серверов.
---

# На домашнем сервере

В CasaOS, ZimaOS, umbrelOS и похожих системах у вашего сервера есть страница с приложениями. Эти системы запускают приложения Docker, так что и KeptBox на них работает.

## CasaOS и ZimaOS {#casaos-and-zimaos}

1. Откройте **App Store**, перейдите в **Custom Install** и нажмите кнопку импорта.
2. Вставьте этот файл в поле **Docker Compose** и подтвердите:

<<< ../../../deploy/casaos/docker-compose.yml

3. Установите и откройте KeptBox со стартовой страницы.

Ваши файлы лежат в `/DATA/AppData/keptbox/data/files/<username>/`. Хотите хранить их на другом диске? Тогда до установки поменяйте путь в томе до `:` — например, `/DATA/AppData/keptbox/data` на `/mnt/hdd/keptbox`.

## umbrelOS {#umbrelos}

1. Откройте **App Store**, затем меню **⋯** и выберите **Community App Stores**.
2. Добавьте адрес `https://github.com/keptbox/umbrel-app-store`
3. Откройте магазин KeptBox, установите KeptBox и создайте первую учётную запись.

Ваши файлы лежат в папке данных приложения на Umbrel по пути `data/keptbox/files/<username>/`.

## Portainer, Dockge и другие {#portainer-dockge-and-others}

KeptBox запустится в любой системе, которая понимает Docker Compose. Создайте новый стек и вставьте этот файл:

<<< ../../../deploy/compose.yml

В этом случае папка `./data` будет рядом с файлом стека. Хотите хранить файлы в другом месте? Укажите вместо неё полный путь.

Далее: [Первые шаги](/start/first-steps).
