# Все команды

KeptBox — это одна программа, `kept`. Обычно вам нужна только команда `serve`, которая запускает сервер. Остальные нужны для обслуживания.

::: tip Где их запускать
С **Docker** запускайте команды в папке с файлом `compose.yml`. С **systemd** — от имени пользователя `kept`, указывая папку с данными через `--data-dir`. У каждой команды можно спросить справку с помощью `-h`, например `kept move -h`.
:::

| Команда | Что делает | Сервер |
|---|---|---|
| [`kept serve`](#start-the-server) | Запускает сервер | |
| [`kept backup`](#copy-the-database) | Копирует базу данных | Может работать |
| [`kept restore`](#bring-back-an-encrypted-backup) | Восстанавливает файлы из зашифрованной резервной копии | Не нужен |
| [`kept move`](#move-the-data-to-another-disk) | Переносит данные на другой диск | Остановлен |
| [`kept database copy`](#change-the-database) | Копирует между SQLite и PostgreSQL | Остановлен |
| [`kept update`](#update-and-go-back) | Устанавливает новую версию или возвращает прежнюю | Может работать; для отката должен быть остановлен |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Отключает двухэтапный вход для пользователя | Может работать |
| [`kept version`](#which-version) | Показывает текущую версию | Может работать |

## Запуск сервера {#start-the-server}

Обычно это делает служба или контейнер. Вручную, чтобы что-нибудь проверить:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Все её флаги доступны и как [настройки](/run/settings).

## Копирование базы данных {#copy-the-database}

Безопасно выполнять, пока сервер работает. Команда выведет путь к сохранённой копии.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Это только база данных, без ваших файлов: подробнее в разделе [Резервные копии](/run/backups).

## Восстановление из зашифрованной копии {#bring-back-an-encrypted-backup}

Нужны только сама резервная копия и её парольная фраза — это сработает даже на машине, где никогда не стоял KeptBox. Папка для восстановления должна быть пустой.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Перенос данных на другой диск {#move-the-data-to-another-disk}

Команда проверит свободное место, скопирует файлы, сверит каждый байт и только после этого переключится на новый диск. Старая копия останется, пока вы её не удалите.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

Когда убедитесь, что всё работает, удалите старую копию:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Если диск подключился по другому пути, укажите, где теперь лежат данные: передайте `--found /new/path/keptbox` вместо папки назначения. Подробнее — в разделе [Выбор диска](/start/disk).

## Смена базы данных {#change-the-database}

Проще всего сделать это через *Администрирование → Сервер → База данных* в веб-приложении. Вручную, при остановленном сервере:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

Исходная база данных при этом не меняется. Все подробности, включая возврат обратно, — на странице [PostgreSQL](/run/database).

## Обновление и откат {#update-and-go-back}

В Docker обновляется сам образ:

```sh
docker compose pull && docker compose up -d
```

Без Docker:

```sh
sudo kept update --check    # только проверить, есть ли новая версия
sudo kept update
sudo systemctl restart keptbox
```

Как вернуться к прежней версии, описано в разделе [Обновления и откат](/run/updates).

## Помощь тем, кто не может войти {#help-someone-who-cannot-sign-in}

Если человек потерял и телефон, и коды восстановления:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Какая версия установлена {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Просмотр журнала {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
