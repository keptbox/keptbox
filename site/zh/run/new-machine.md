# 迁移到另一台机器

KeptBox 的全部数据都在数据文件夹里：文件、账户、共享、历史版本和设置。把这个文件夹带走，新机器就会和原来一模一样。

::: tip 只是换一块磁盘？
在同一台机器上，`kept move` 可以帮你自动迁移，并逐字节校验：[选择磁盘](/start/disk)。
:::

## 1. 停止旧服务器 {#_1-stop-the-old-server}

切勿在服务器运行时复制这个文件夹，否则数据库可能在写入一半时被复制下来。

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. 复制数据文件夹 {#_2-copy-the-data-folder}

使用 Docker 时，这个文件夹是 `./data`；使用 systemd 服务时，则是 `/srv/kept`。如果里面有一个名为 `location` 的文件，说明数据之前迁移到了另一块磁盘：该文件记录了实际位置，请复制那里指向的文件夹。

在新机器上运行以下命令（将其中的地址替换为你的实际用户名和主机名）：

::: code-group

```sh [Docker]
mkdir keptbox && cd keptbox
rsync -aH --info=progress2 you@old-server:keptbox/data/ ./data/
rsync you@old-server:keptbox/compose.yml .
```

```sh [systemd]
sudo rsync -aH --info=progress2 you@old-server:/srv/kept/ /srv/kept/
sudo chown -R kept:kept /srv/kept
```

:::

请注意两个文件夹路径末尾的 `/`。使用 systemd 时，请先在新机器上[安装 KeptBox](/start/linux)，然后再停止服务。你在旧机器上登录所用的账户必须有权限读取该文件夹。

## 3. 启动新服务器 {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

请使用与原来相同或更新的 KeptBox 版本。像之前一样，用原来的密码登录即可。

## 4. 将各项设置指向新服务器 {#_4-point-everything-to-it}

- 如果服务器地址变了，请将 `KEPT_PUBLIC_URL` 改为[新地址](/start/outside)，并在应用的 *设置* 顶部更新地址。
  你也可以用新地址重新登录。只要用的是同一个账户，手机就会保留原有文件，不会把所有文件再上传一遍。
- 通行密钥与主机名绑定。如果主机名变了，请先用密码登录，然后重新添加通行密钥。
- 之前创建的共享链接只有在地址不变时才会继续有效。

在新机器上打开几个文件和照片确认无误之前，请先保留旧文件夹。

::: warning 一次只用一台
不要同时继续使用两台服务器。它们互不相知，你在其中一台添加的内容不会出现在另一台上。
:::
