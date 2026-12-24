# 所有命令

KeptBox 只有一个程序：`kept`。平时你几乎只需要用来启动服务器的 `serve`，其余命令都用于日常维护。

::: tip 在哪里运行命令
使用 **Docker** 时，请在包含 `compose.yml` 的文件夹中运行命令。使用 **systemd** 时，请以 `kept` 用户身份运行，并用 `--data-dir` 指定数据文件夹。每个命令加上 `-h` 都能查看用法说明，例如 `kept move -h`。
:::

| 命令 | 用途 | 服务器状态 |
|---|---|---|
| [`kept serve`](#start-the-server) | 启动服务器 | |
| [`kept backup`](#copy-the-database) | 备份数据库 | 可运行 |
| [`kept restore`](#bring-back-an-encrypted-backup) | 从加密备份中恢复文件 | 无需运行 |
| [`kept move`](#move-the-data-to-another-disk) | 将数据迁移到另一块磁盘 | 需停止 |
| [`kept database copy`](#change-the-database) | 在 SQLite 和 PostgreSQL 之间复制数据 | 需停止 |
| [`kept update`](#update-and-go-back) | 安装新版本或回退到旧版本 | 可运行；回退时需停止 |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | 为某人关闭两步登录 | 可运行 |
| [`kept version`](#which-version) | 显示当前版本 | 可运行 |

## 启动服务器 {#start-the-server}

这项工作通常由系统服务或容器自动完成。如果想手动启动测试一下：

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

它的所有参数也都可以作为[设置](/run/settings)来配置。

## 备份数据库 {#copy-the-database}

服务器运行时也可以安全执行。完成后会打印出副本的保存位置。

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

这只会备份数据库，不包含你的文件：详情见[备份](/run/backups)。

## 从加密备份中恢复 {#bring-back-an-encrypted-backup}

只需要备份和对应的口令就能恢复，哪怕是在从未装过 KeptBox 的机器上也行。目标文件夹必须为空。

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## 将数据迁移到另一块磁盘 {#move-the-data-to-another-disk}

它会先检查剩余空间、复制数据并逐字节校验，全部无误后才会切换过去。旧副本会一直保留，直到你手动删除。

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

确认一切正常后，再删除旧副本：

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

如果磁盘重新挂载到了别的路径，可以用 `--found /new/path/keptbox` 代替目标文件夹，告诉它数据现在在哪里。更多内容请见[选择磁盘](/start/disk)。

## 更换数据库 {#change-the-database}

最简单的方法是在网页应用中打开 *管理 → 服务器 → 数据库*。如果想手动操作，请先停止服务器：

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

源数据库不会被修改。完整说明（包括如何迁回）请见 [PostgreSQL](/run/database)。

## 更新与回退 {#update-and-go-back}

使用 Docker 时，直接更新镜像即可：

```sh
docker compose pull && docker compose up -d
```

不使用 Docker 时：

```sh
sudo kept update --check    # 仅检查是否有新版本
sudo kept update
sudo systemctl restart keptbox
```

如需回退到之前的版本，请见[更新与回退](/run/updates)。

## 帮助无法登录的人 {#help-someone-who-cannot-sign-in}

如果有人丢失了手机，也找不到恢复代码：

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## 查看版本 {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## 查看日志 {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
