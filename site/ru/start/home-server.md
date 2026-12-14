---
description: Установите KeptBox на CasaOS, ZimaOS, Portainer, Dockge и другие системы для домашних серверов с помощью одного compose-файла.
---

# На домашнем сервере

CasaOS, ZimaOS и похожие системы — это панели с приложениями для вашего сервера. Они запускают Docker-приложения, поэтому запустят и KeptBox.

## CasaOS и ZimaOS {#casaos-and-zimaos}

1. Откройте **App Store**, перейдите в **Custom Install** и нажмите кнопку импорта.
2. Вставьте этот файл в поле **Docker Compose** и подтвердите:

<<< ../../../deploy/casaos/docker-compose.yml

3. Установите и откройте KeptBox со стартовой страницы.

Ваши файлы лежат в `/DATA/AppData/keptbox/data/files/<username>/`. Хотите хранить их на другом диске? Тогда до установки поменяйте путь в томе до `:` — например, `/DATA/AppData/keptbox/data` на `/mnt/hdd/keptbox`.

::: tip В самом магазине
В их магазинах приложений KeptBox пока нет. Его добавят туда после первого релиза.
:::

## Portainer, Dockge и другие {#portainer-dockge-and-others}

KeptBox запустится в любой системе, которая понимает Docker Compose. Создайте новый стек и вставьте этот файл:

<<< ../../../deploy/compose.yml

В этом случае папка `./data` будет рядом с файлом стека. Хотите хранить файлы в другом месте? Укажите вместо неё полный путь.

Далее: [Первые шаги](/start/first-steps).
