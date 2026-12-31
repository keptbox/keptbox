# 安装 KeptBox

KeptBox 是一个独立的程序，不需要运行其他服务。一台 Raspberry Pi 4 或 1 GB 内存的 VPS 就足够了。你的文件会以普通文件的形式保存在数据文件夹中。

- [1. 启动服务](#1-start-it)：使用 Docker，或用 systemd 运行二进制文件
- [2. 初次使用](#2-first-steps)
- [3. 从外部访问](#3-reaching-it-from-outside)：Tailscale、Cloudflare Tunnel、Caddy、nginx
- [4. 连接文件管理器和 rclone（WebDAV）](#4-connecting-file-managers-and-rclone-webdav)
- [5. 备份](#5-backups)
- [6. 更新与回滚](#6-updating-and-rolling-back)
- [7. 设置](#7-settings)
- [8. 故障排查](#8-troubleshooting)

## 1. 启动服务 {#_1-start-it}

### 使用 Docker（推荐） {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # 或：podman compose up -d
```

打开 `http://<this machine>:8080`。文件会保存在 `./data/files/<username>/` 中。

服务器以 `./data` 所有者的身份运行，从不使用 root 身份。如果是 Docker 以 root 身份新建的空文件夹，首次启动时会自动将其归属给 uid 1000（可通过 `KEPT_UID` 和 `KEPT_GID` 指定其他用户）。如果 `./data` 归属 root 且里面已有文件，服务器会拒绝启动：请先用 `sudo chown -R` 将它交给正确的用户。

如果使用无 root 模式的 Podman（例如 Fedora 及类似系统），需要在 `kept` 服务中加上两项配置：在卷挂载末尾加上 `:Z`（`- ./data:/data:Z`），否则 SELinux 会阻止容器访问 `./data`；并加上 `userns_mode: keep-id`，这样服务器就会以你的身份运行，`./data` 里的文件也会归你所有，而不是归属于一个只有 Podman 认识的数字 ID。`podman-compose up -d` 使用的是同一个配置文件。

compose.yml 还会挂载宿主机上的 `/mnt` 和 `/media`，Linux 通常会把其他磁盘挂载在这里：如果机器有不止一块磁盘，首次设置页面会询问你要把文件放在哪块磁盘上，并保存在该磁盘的 `keptbox` 文件夹中（`./data` 里会保留一个小文件指向那里）。KeptBox 需要该位置的写入权限：请把磁盘上的目标文件夹归属给 KeptBox 运行所用的用户（默认为 uid 1000，除非通过 `KEPT_UID` 另行指定）。在启用 SELinux 的系统（如 Fedora）上，需要在 `kept` 服务中加上 `security_opt: [label=disable]`，容器才能看到这些磁盘；切勿在 `/mnt` 上加 `:Z`，否则会重新标记整块磁盘。如果只想把所有内容都留在 `./data` 中，删掉那两行挂载配置即可。

<!-- #endregion docker -->

### 不使用 Docker（systemd） {#without-docker-systemd}

<!-- #region systemd -->

以下命令会为你的 64 位电脑或 Raspberry Pi 下载最新的[发布版本](https://github.com/keptbox/keptbox/releases/latest)，校验无误后保存为 `kept`：

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

接着将它配置为系统服务，并为其创建专用用户：

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> 该服务默认只监听 `127.0.0.1:8080`，适合搭配 Tailscale 或反向代理使用。如果想从局域网内的其他设备打开 KeptBox，需要将 `KEPT_LISTEN` 改为 `:8080`：运行 `sudo systemctl edit keptbox`，添加下面两行，然后重启服务。

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

该服务处于沙盒限制下，只能写入 `/srv/kept`。如需使用其他磁盘，请参阅[磁盘与 systemd 服务](#disks-and-the-systemd-service)。

<!-- #endregion systemd -->

### 选择磁盘 {#which-disk}

<!-- #region which-disk -->

KeptBox 把所有内容都存放在同一个文件夹里：你的文件、旧版本和数据库。默认位置是 `./data`，位于程序所在的磁盘。如果那是一块小容量磁盘或存储卡，而机器上另接了更大的硬盘，建议把数据放到更大的硬盘上，也能减少存储卡的磨损。

要把现有服务器迁移到 `/mnt/hdd/keptbox`，请先停止服务，然后运行以下命令（Docker 环境）：

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

如果使用 systemd 服务（目标文件夹必须归 `kept` 用户所有，且服务必须[获准写入该位置](#disks-and-the-systemd-service)）：

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

该命令会先检查可用空间，完整复制所有内容并逐字节校验，确认无误后才切换过去。你的启动命令不用改：`./data` 中会留下一个小文件指向新位置。旧副本会保留，直到你运行 `kept move --remove-old` 将其删除。在新部署且挂有多块磁盘的服务器上，网页应用的首个页面会询问数据存放位置，除非你已经通过 `--data-dir` 或 `KEPT_DATA_DIR` 指定了文件夹。设置 `KEPT_ASK_DISK=true` 即使在指定了文件夹的情况下也会询问，并以指定文件夹作为起点：Docker 镜像默认开启了此项，以 `/data` 为起点，并列出 compose.yml 挂载的磁盘供选择。

| 文件系统 | 能否使用？ | 注意事项 |
| --- | --- | --- |
| ext4、xfs、btrfs、ZFS | 可以，最佳选择 | 支持所有者、权限和文件系统日志 |
| NTFS | 可以 | 适合与 Windows 共享的磁盘。它没有所有者概念，因此任何能登录这台机器的人都能读取文件。已通过 `ntfs3` 和 `ntfs-3g` 两种 Linux 驱动测试 |
| exFAT | 仅在别无选择时使用 | 没有所有者和文件系统日志：断电或直接拔盘可能导致损坏 |
| FAT32 | 不可以 | 无法存放超过 4 GB 的单个文件 |
| NFS、SMB 及其他网络驱动器 | 不可以 | 数据库无法依赖网络驱动器上的文件锁，可能会导致损坏 |

KeptBox 在打开数据库时会自动检测磁盘。如果磁盘不支持快速模式，会自动改用较慢的模式，并在日志中说明。

**开机自动挂载磁盘。** 请在 `/etc/fstab` 中使用 `UUID=` 添加该磁盘并加上 `nofail` 选项，以确保挂载路径保持不变。如果找不到磁盘，KeptBox 不会启动，并会说明原因，不会在原地新建一个空服务器。在 systemd 服务下，它会持续重试，等磁盘就绪后自动启动。如果磁盘重新挂载到了别的路径，请运行 `kept move --found /new/path/keptbox`。

**如果磁盘在服务器运行期间断开**，数据不会丢失。客户端应用和网页都会提示磁盘不可用，不会向系统盘写入任何内容；等磁盘重新接回后，一切都会恢复正常。

**用固态硬盘（SSD）存数据库，用机械硬盘存文件（可选）。** 如果只有一块磁盘，或已把 KeptBox 的所有数据都放在一块大容量磁盘上，就可以跳过这一步。
所有内容都会照旧留在数据文件夹里。如果两种硬盘都有，请用 `KEPT_FAST_DIR` 指定 SSD 上的一个文件夹，然后重启
服务器。KeptBox 会先把数据库移过去，再把照片的缩略图也移过去。你的文件仍留在原处。
这样，查看列表、搜索和浏览照片时都从 SSD 读取数据，直到有人打开文件，机械硬盘才需要唤醒。

使用 Docker 时，在 `compose.yml` 中这样设置：

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

使用 systemd 服务时，请先用 `sudo install -d -o kept -g kept /ssd/keptbox` 创建文件夹并将其归属给 `kept` 用户，再运行
`sudo systemctl edit keptbox`，添加以下几行：

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

每张照片的缩略图约占 0.5 MB，1 万张约占 5 GB。数据库的每日备份仍和你的文件放在一起，
这样即使一块磁盘坏了，也不会同时丢失数据库和备份。

- 这两个文件夹要配套使用。手动复制时，请先停止服务器，再把两个文件夹一起复制。要让副本和原服务器同时运行，
  请将副本的 `KEPT_FAST_DIR` 指向复制出来的 SSD 文件夹。KeptBox 不允许副本使用原服务器的数据库启动。
- 删除这项设置后，数据库仍留在 SSD 上。设为 `KEPT_FAST_DIR=off` 可将数据库移回数据文件夹，
  指定其他文件夹则会将数据库移到那里。
- 如果找不到指定的文件夹，KeptBox 不会启动，并会说明原因，不会用空数据库启动。
- 要回退到还不支持这项设置的旧版本，请先用 `KEPT_FAST_DIR=off` 启动一次。
- 如果 SSD 丢失或损坏，你的文件和数据库的每日备份都还在另一块磁盘上。请停止 KeptBox，删除数据文件夹中的
  `.kept/fast`，将 `.kept/backups` 中最新的文件复制为 `.kept/db.sqlite`，然后重新启动。启动时可以用
  `KEPT_FAST_DIR` 指定新 SSD 上的文件夹，也可以不设这一项。账户、共享和设置都会恢复到备份当天的状态。
  如果用的是由 KeptBox 自动配置的 PostgreSQL，还要删除 `.kept/database`，并改用以下命令从备份生成数据库文件：
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`。之后可以在管理页面重新选择 PostgreSQL。

**把多块磁盘合并使用。** KeptBox 只使用一个数据文件夹，因此请交由 Linux 来合并磁盘，例如使用 LVM、btrfs 或 ZFS。做成镜像后，损坏一块盘也不会丢失数据，代价是可用空间减半。不带镜像地直接拼接，只要坏一块盘就可能丢失全部数据。镜像不能替代备份。`mergerfs` 和 Unraid 的共享目录
（`/mnt/user`）适合存放文件，但不适合存放数据库。如果你的数据放在其中之一，
请用 `KEPT_FAST_DIR` 把数据库放到缓存盘或 SSD 上。

<!-- #endregion which-disk -->

## 2. 初次使用 {#_2-first-steps}

<!-- #region first-steps -->

1. 打开服务器地址。首次访问时会提示你**创建管理员账户**，接着选择如何识别照片中的人脸（系统已根据服务器内存预先选好对应选项）。
2. 在*设置 → 账户 → 管理 → 人员 → 添加人员*中添加需要访问的人，如有需要还可以设置存储配额。其他人无法自行注册。
3. 可选：添加**通行密钥**（*设置 → 账户 → 通行密钥*），用指纹或手机登录。这需要通过 HTTPS 和域名访问：请参阅[从外部访问](#3-reaching-it-from-outside)。

通过其他方式（如文件管理器、rsync、SMB）复制到 `data/files/<username>/` 中的文件会在几秒内显示出来，放到已添加磁盘上的内容也一样。如果文件夹本身是网络共享（NFS、SMB），KeptBox 会每 15 分钟检查一次更改。

<!-- #endregion first-steps -->

## 3. 从外部访问 {#_3-reaching-it-from-outside}

<!-- #region outside -->

在家庭网络中，直接使用普通的 `http://192.168.x.x:8080` 就能使用绝大多数功能，除了以下两项：

- **通行密钥**：浏览器只允许在带域名的 HTTPS 地址（或 `localhost`）上使用；
- **通过 Windows 资源管理器使用 WebDAV**：Windows 只会通过 HTTPS 发送密码。

如需从家庭网络外部访问或启用 HTTPS，请选择以下方式之一：

> [!NOTE]
> 浏览器一旦通过 HTTPS 访问过 KeptBox，KeptBox 就会告知浏览器（通过有效期一年的 HSTS）之后不再对该主机名使用普通 `http://`。以后如果想把同一个主机名改回普通 HTTP，在这些浏览器里将无法打开；如需普通 HTTP，请换用其他主机名（或 IP 地址）。你域名下的其他主机名不受影响。

> [!WARNING]
> 下面的每种方式都会设置 `KEPT_TRUST_PROXY=true`，让 KeptBox 信任代理给出的请求来源地址。请确保除代理外，其他任何连接都无法直接访问它：在 `compose.yml` 中配置 `ports: ["127.0.0.1:8080:8080"]`，如果不使用 Docker 则设置 `KEPT_LISTEN=127.0.0.1:8080`。如果端口对外开放，同一网络中的任何人都可能自行伪造该请求头，从而绕过输错密码后的等待限制。如果你的手机也会直接通过家庭地址访问，端口就必须在你的网络内保持开放，这时就取决于同一网络里有哪些人了。

### Tailscale（最简单，仅限私人访问） {#tailscale-simplest-private}

只有你自己的设备能访问，且无需开放任何端口。在 Tailscale 管理控制台中启用 MagicDNS 和 HTTPS 证书，然后在服务器上运行：

```sh
tailscale serve --bg 8080
```

现在，你的设备就可以通过 `https://<machine>.<tailnet>.ts.net` 访问 KeptBox，使用的是标准 HTTPS 端口：地址里不要加 `:8080`，也不要用 Tailscale IP。（如果加上端口，连上的是 KeptBox 的普通 HTTP，浏览器会报 `ERR_SSL_PROTOCOL_ERROR`。）运行 `tailscale serve status` 可以查看当前对外提供的内容。同时请设置：

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel（公开访问，无需开放端口） {#cloudflare-tunnel-public-no-open-ports}

用 `cloudflared` 创建一条指向 `http://localhost:8080` 的隧道，并绑定一个主机名。然后设置 `KEPT_TRUST_PROXY=true` 和 `KEPT_PUBLIC_URL=https://your.hostname`。

> [!NOTE]
> Cloudflare 免费方案限制单个请求最大为 100 MB。网页应用的上传不受影响，因为文件会分成 32 MB 的分片发送。但通过隧道进行的单个超过 100 MB 的 WebDAV 上传会失败。这类大文件请改用网页应用或 Tailscale。

### 使用自有域名与 Caddy {#your-own-domain-with-caddy}

Caddy 会自动申请和续期证书。将你的域名 DNS 解析指向服务器，开放 80 和 443 端口，然后使用 [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile)：

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

设置 `KEPT_TRUST_PROXY=true` 和 `KEPT_PUBLIC_URL=https://kept.example.com`。

### 使用自有域名与 nginx {#your-own-domain-with-nginx}

请使用 [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf)。nginx 的默认配置并不适合文件服务器，该配置文件中的以下几行非常关键：

| 设置 | 原因 |
|---|---|
| `client_max_body_size 0` | 默认值（1 MB）会拒绝几乎所有上传 |
| `proxy_request_buffering off` | 让上传内容流式转发，而不是先缓存在代理服务器上 |
| `proxy_buffering off` | 让实时更新和下载流式传输 |
| `proxy_read_timeout 1h` | 满足长时间上传和空闲的实时更新连接 |
| `proxy_set_header Host $host` | 通行密钥和链接需要真实的主机名 |
| `proxy_set_header X-Forwarded-Proto $scheme` | 安全 Cookie 和通行密钥需要知道当前使用的是 HTTPS |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox 需要知道是谁在请求：以便放慢猜密码的速度，并区分在家里的手机和远在外面的手机 |

设置 `KEPT_TRUST_PROXY=true` 和 `KEPT_PUBLIC_URL=https://kept.example.com`。

以上两种配置都已在运行中的服务器前经过实测：200 MB 上传（网页和 WebDAV）、实时更新、安全 Cookie、通行密钥，以及在伪造 `X-Forwarded-For` 时仍能获取正确的客户端地址。

<!-- #endregion outside -->

## 4. 连接文件管理器和 rclone（WebDAV） {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

在<em>设置 → 文件 → 应用密码（WebDAV）</em>中为每台设备创建一个密码。你会获得服务器地址（`https://…/dav/`）、你的用户名和密码。账户密码不能用于 WebDAV。

- **Windows：** 文件资源管理器 → 此电脑 → 映射网络驱动器 → “连接到可用于存储文档和图片的网站…”。仅支持 HTTPS。
- **macOS：** 访达 → 前往 → 连接服务器（⌘K）。
- **Linux：** Dolphin：`webdavs://host/dav/`；Nautilus，*其他位置*：`davs://host/dav/`。
- **rclone：** `rclone config` → WebDAV → 供应商 **`owncloud`**。选择该供应商可保留文件时间并可靠地发现更改。如果选“other”，rclone 只会比较文件大小。

通过 WebDAV 删除的文件会移到回收站，方便撤销客户端的误操作。

<!-- #endregion webdav -->

## 5. 备份 {#_5-backups}

<!-- #region backups -->

请备份整个数据文件夹。里面包含你的文件（`files/`）以及 KeptBox 的状态数据（`.kept/`：数据库、旧版本、回收站）。

1. 生成一份一致的数据库副本，KeptBox 运行时也可以安全执行：
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   命令会输出该副本的路径（位于 `.kept/backups/` 中）。
2. 然后用任意备份工具（例如 restic）备份数据文件夹：
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

因为文件都是普通文件，也可以随时用任意工具单独恢复。完整恢复的步骤是：停止 KeptBox，放回数据文件夹，然后用第 1 步生成的副本替换 `.kept/db.sqlite`（如果使用了 `KEPT_FAST_DIR`，还要删除 `.kept/fast`）。如果使用 PostgreSQL，副本是一个 `.keptdump.gz` 文件，可通过 `kept database copy --from <copy> --to postgres://…` 导入到一个空数据库中。

<!-- #endregion backups -->

### 通过网页应用备份 {#backups-from-the-web-app}

<!-- #region backups-web -->

管理员可在*管理 → 存储空间与备份*中添加目标位置：可以是这台服务器上的另一块磁盘，也可以是 [rclone](https://rclone.org) 支持的约 70 种云服务中的任意一种。接着，每个人都可以在*设置 → 文件 → 备份*中开启自己的备份并选择存放位置。备份会在每晚由管理员指定的时间自动运行（默认按服务器时间为 03:00），并且只发送新增或更改的内容。“备份”窗口会显示每个位置的剩余空间以及备份进度。

**备份到磁盘时**，备份结果是不依赖 KeptBox 就能直接打开的普通文件；已删除和被更改的文件会保留 30 天。是否加密可以自行选择。**备份到云端时**，备份始终会加密，使用只有你知道的口令。

**其他云服务。** 在服务器上以 KeptBox 运行所用的用户身份执行一次 `rclone config`。完成后，
该服务就会出现在“管理 → 存储空间与备份 → 云服务”中。rclone 会直接与云服务通信，
不需要把它挂载成磁盘。如果服务器上没有浏览器，请在 rclone 询问是否使用浏览器时输入 `n`。
它会告诉你该在有浏览器的电脑上运行什么命令。

**如果使用 Docker**，镜像里已包含 rclone。请在 `compose.yml` 所在的文件夹中运行：

```sh
docker compose exec kept rclone config
```

如果是用其他方式（CasaOS、Umbrel、`docker run`）启动的，请运行 `docker exec -it <container> rclone config`。
设置和云服务的登录信息都保存在数据文件夹下的 `.kept/rclone` 中，
换用新镜像或运行 `kept move` 都不会丢失这些信息。

如果想沿用已有的 rclone 设置，请挂载配置文件所在的**文件夹**，不要单独挂载 `rclone.conf`，
并指定配置文件的位置：

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

运行 KeptBox 的用户（uid 默认为 1000，可通过 `KEPT_UID` 更改）必须有权写入这个文件夹。
rclone 每次更新登录凭据时都会用新文件替换旧文件。单独挂载的文件无法替换，
一旦登录凭据过期，备份就会停止。

**恢复文件。** 在“备份”窗口中选择“恢复”并指定日期。文件会作为一个新文件夹恢复到“我的文件”中，现有内容不会受到任何改动。如果是在新服务器上或重装之后：先添加相同的备份位置，打开“备份”窗口，选择“恢复较早的备份”并输入口令。云端备份必须凭借口令才能打开，请务必把口令保存在这台服务器以外的地方。
磁盘上的普通副本不需要口令。重装后，你可以在备份磁盘的 `<your username>/files` 文件夹里找到这些文件，
手动把它们复制回来。KeptBox 会保留原文件夹和里面的内容，在同一目录下另建一个文件夹来存放新账户的备份。

文件备份不包含账户、共享、回收站或旧版本。如需备份这些内容，请同时保留一份数据库副本（`kept backup`）。

<!-- #endregion backups-web -->

## 6. 更新与回滚 {#_6-updating-and-rolling-back}

<!-- #region updating -->

KeptBox 每天会向 GitHub 查询一次是否有新版本，除非你在初次设置或“管理”页面关闭了该选项（或在启动时设置了 `KEPT_UPDATE_URL=off`）。它不会发送任何关于你服务器的信息：GitHub 只会看到有服务器发起了查询以及来源地址。有新版本时，管理员会在侧边栏底部的版本号旁看到一行安静的提示，也可以在*管理 → 服务器 → 更新*中查看。只有在修复安全漏洞时，页面顶部才会出现横幅提示。KeptBox 只信任使用其内置密钥签名的发布版本。

使用 Docker 时，在 `compose.yml` 所在目录更新镜像：

```sh
docker compose pull && docker compose up -d
```

如果不使用 Docker，且运行 KeptBox 的用户有权替换程序文件，在“管理”页面点击**立即更新**并输入密码，KeptBox 就会自行安装更新并重启。但在上面的 systemd 服务配置中，特意不允许它这么做：程序归 root 所有，而服务只能写入数据目录。在这种情况下，页面会给出相应的命令：

```sh
sudo kept update --check    # 只检查是否有新版本
sudo kept update
sudo systemctl restart keptbox
```

更新时可以跨越任意多个版本。在修改数据库结构前，KeptBox 会先在 `.kept/backups/db-v<old version>-<time>.sqlite` 保存一份副本。旧版本绝不会打开由新版本写入的数据库，而是直接拒绝启动。

使用 Docker 回滚的方法是：停止 KeptBox，将该备份文件覆盖回 `.kept/db.sqlite`，然后启动之前的镜像。

`kept update` 只会安装更新的版本。替换旧程序前会先试运行新程序，且旧程序会保留在旁边。该命令不会自动重启服务器。通过 `--from` 可以指定其他清单（包括本地文件），适合无法联网的服务器。

不使用 Docker 时，如需回滚，请先停止服务：

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # 让 root 恢复的文件重新归服务用户所有
sudo systemctl start keptbox
```

如果新版本升级过数据库，命令会停下来并给出说明。加上 `--restore-database` 即可
恢复升级前保存的副本。在这期间更改过的账户、共享和设置也会一并回到升级前的状态。
在这期间退出登录的设备不会自动恢复登录，已删除的应用密码和链接仍然无效，
被移出文件夹的人仍无法访问该文件夹。登录时仍用回滚前的密码。在这期间放入锁定文件夹的照片
会回到原来的位置，请重新放入锁定文件夹。之后新增的文件仍保留在磁盘上，
下次扫描就会发现它们。当前的数据库则会以 `.before-rollback-<time>` 的名称保留在旁边。

如果你手动用副本替换数据库，设备的登录状态、链接和密码都会恢复到制作副本当天的状态。
请在服务启动后逐一检查。

同一个数据文件夹不能同时运行两个服务器：第二个会拒绝启动。

<!-- #endregion updating -->

## 7. 设置 {#_7-settings}

<!-- #region settings -->

所有设置都有开箱即用的默认值。可通过环境变量进行配置（运行 `kept serve -h` 查看命令行参数）。

开关类设置接受 `on` 和 `off`，或 `true`、`false`、`yes`、`no`、`1` 和 `0`。服务器启动时会说明哪些设置无法读取，以及改用什么值。只有决定何时删除文件的两项——`KEPT_TRASH_DAYS` 和 `KEPT_VERSION_DAYS`——在填成数字之前会阻止启动。

| 变量 | 默认值 | 说明 |
|---|---|---|
| `KEPT_DATA_DIR` | `./data`（Docker 中为 `/data`） | 文件和状态数据的存放位置 |
| `KEPT_FAST_DIR` | — | 快速磁盘（SSD）上存放数据库和缩略图的文件夹。文件仍留在数据文件夹里。设为 `off` 可将数据库和缩略图移回去（请参阅[选择磁盘](#which-disk)） |
| `KEPT_LISTEN` | `:8080` | 监听地址和端口 |
| `KEPT_TRUST_PROXY` | `false` | 信任来自反向代理的 `X-Forwarded-*` 请求头 |
| `KEPT_PUBLIC_URL` | — | 外部访问地址，例如 `https://kept.example.com`：供 Cookie 和通行密钥识别 HTTPS |
| `KEPT_SCAN_INTERVAL` | `auto` | 全面检查在 KeptBox 之外所做的更改。`auto`：每天全面检查一次。只有无法监视的位置才会每 15 分钟检查一次，包括网络共享和磁盘池，其中对磁盘池的额外检查只在有人使用 KeptBox 时进行。也可填具体时间，如 `12h`（`0` = 从不） |
| `KEPT_WATCH` | `true` | 在几秒内感知数据文件夹和已添加磁盘中的更改 |
| `KEPT_PREVIEW_WORKERS` | 最多 4 个，与 CPU 核心数相同；内存低于 4 GB 时为 CPU 核心数的一半，介于 2 到 4 个之间 | 同时处理缩略图和压缩包列表的工作线程数 |
| `KEPT_VERSION_DAYS` | `90` | 旧文件版本的保留天数（每个文件最新的 3 个版本始终保留；`0` = 永久保留） |
| `KEPT_TRASH_DAYS` | `30` | 回收站中项目的自动删除天数（`0` = 永不删除） |
| `KEPT_DISKS` | — | 服务器上的其他文件夹，以只读方式显示给单个账户，例如 `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb`（请参阅[其他磁盘](#other-disks)） |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | 在网页应用中可供选择磁盘和备份文件夹的根目录范围 |
| `KEPT_BACKUP_TARGETS` | — | 供用户发送加密备份的目标位置，例如 `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox`（请参阅[备份](#backup)） |
| `KEPT_UPDATE_URL` | GitHub 上的发布清单 | 每天检查新版本的清单地址。设为 `off` 表示永不检查。管理员也可以在网页应用中关闭 |
| `KEPT_DROPBOX_APP_KEY` | — | 用于从 Dropbox 导入文件的应用 Key（设置 → 导入文件）。只需提供 Key：登录采用 PKCE 流程，由用户粘贴 Dropbox 显示的授权码，因此无需设置 secret 和重定向地址（ADR 0037）。请注册一个包含 `files.content.read` 和 `files.metadata.read` 权限的应用（scoped app） |
| `KEPT_FACES` | 安装了 Python 和 OpenCV 时开启 | 设为 `off` 可关闭照片人脸识别 |
| `KEPT_DATABASE` | — | 留空：使用数据文件夹中的 SQLite。也可填写 `postgres://user:password@host/name`（请参阅[用 PostgreSQL 替代 SQLite](#postgresql-instead-of-sqlite)） |
| `KEPT_HELPERS` | 开启（Linux，x86-64） | 设为 `off`：不自动下载自带的 ffmpeg、Python 或 OpenCV（请参阅[人脸识别以及视频和 PDF 预览图](#faces-and-pictures-of-videos-and-pdfs)） |
| `KEPT_FACES_PYTHON` | 自动下载的版本，否则为 `python3` | 用于人脸识别的 Python 路径 |
| `KEPT_FRAMES` | 安装了 ffmpeg/pdftoppm 时开启 | 设为 `off` 可关闭视频和 PDF 预览图生成 |
| `KEPT_LOG_LEVEL` | `info` | `debug`、`info`、`warn`、`error` |
| `KEPT_LOG_FORMAT` | `text` | `text` 或 `json` |

<!-- #endregion settings -->

### 用 PostgreSQL 替代 SQLite {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

默认的 SQLite 无需额外配置，足以满足家庭或小型办公室的需要。如果有许多人同时使用，或者你已经在运行 PostgreSQL，则可以选择 PostgreSQL。

**由 KeptBox 自动配置。** 如果系统上已安装 PostgreSQL，在初次设置时（或之后在管理页面）选择 PostgreSQL，并保持选中“由 KeptBox 自动配置”，无需输入任何内容。KeptBox 会在数据文件夹的 `.kept/postgres` 中创建数据库，随自身一起启动和停止，并仅通过其他用户无法打开的目录中的套接字（socket）与之通信，不会在网络上监听端口。它每天都会连同其他数据库备份一起保存到 `.kept/backups/` 中。Docker 镜像已内置 PostgreSQL 17；在其他机器上可通过系统包管理器安装（Debian 和 Ubuntu 上运行 `sudo apt install postgresql`，Fedora 上运行 `sudo dnf install postgresql-server`），然后点击“重新检查”。KeptBox 和 PostgreSQL 都不能以 root 身份运行，请为 KeptBox 使用专用用户（systemd 服务和 Docker 镜像均已如此配置）。其日志会写入 `.kept/postgres.log`。

数据库会一直沿用创建时的 PostgreSQL 主版本：当系统引入更新的版本时，通常会把旧版本保留在旁边（Debian 和 Ubuntu 都是如此），否则 KeptBox 在启动时会提示需要哪个版本。如果 PostgreSQL 的程序位于非常规路径，可通过 `KEPT_POSTGRES_BIN` 指定所在文件夹。如需把数据文件夹复制到另一台机器，请先停止服务器：在运行期间直接复制数据库文件夹并不是有效备份（`.kept/backups/` 中的每日副本才是）。

**使用已有的 PostgreSQL。** 如果你已经在运行并备份 PostgreSQL，或者希望数据库放在另一台机器上，请为 KeptBox 创建一个专属的空数据库（如果本机已有正在响应的实例，设置页面会自动填入服务器地址）：

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

然后在网页应用中选择它：初次设置会在创建首个账户前询问数据库选项，并说明各自适用的场景；KeptBox 会测试连接地址并将其保存在 `.kept/database` 中（仅运行用户可读）。你也可以在启动服务器时直接指定，该方式优先级更高，且不会再询问：

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

文件依然存放在数据文件夹中，只有账户、共享和设置会存入 PostgreSQL。数据文件夹和数据库在首次启动时会绑定在一起：如果换成了别的文件夹的数据库，或者原本有数据却连上了空数据库，服务会中止启动并给出提示（使用 `--new-data` 可重新绑定）。

日后想在两者之间切换：前往管理页面的“服务器 → 数据库”项，输入密码即可操作。服务器会重新启动，在暂停对外服务期间复制全部数据、逐表校验，全部无误后才切换到新副本；原数据库不会被修改（SQLite 文件会移入 `.kept/backups/`）。如果切换失败，原数据库会继续使用，管理页面也会说明原因。如果你通过 `KEPT_DATABASE` 指定了数据库，请改在该处修改；或者在停止服务器后运行以下命令（不会改动源数据库，并会校验每张表）：

```sh
kept database copy --to postgres://kept:password@localhost/kept   # 从 SQLite 迁移到 PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # 从 PostgreSQL 迁移到 SQLite
```

之后按需带上（或不带）`KEPT_DATABASE` 启动服务即可；如果是迁移到 SQLite，请把新文件放到 `.kept/db.sqlite`。文件内容的全文搜索索引会在下次启动时从文件中重新读取。在 PostgreSQL 下，升级前备份、每日副本以及 `kept backup` 生成的都是 `.keptdump.gz` 文件，由 KeptBox 自行写入（无需 `pg_dump`）。

<!-- #endregion postgres -->

### 人脸识别以及视频和 PDF 预览图 {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

无需手动安装。在 Linux x86-64 平台上，KeptBox 会在首次启动时自动将所需组件下载到数据文件夹中（`.kept/helpers`，约 185 MB）：包括自带的 Python（含 OpenCV 和 PDFium）以及 ffmpeg。每个文件都会与 KeptBox 内置的 SHA-256 校验和进行比对（ADR 0041）。在下载完成之前，或处于离线环境时，其他功能照常运行，且程序每小时会重试一次。Docker 镜像中已包含这些组件。

在未使用 Docker 的 Raspberry Pi（arm64）上，KeptBox 不会自动下载：请安装系统自带的软件包，然后重启 KeptBox：`sudo apt install ffmpeg poppler-utils python3-opencv`。

初始设置会询问如何识别人脸，在管理页面的“照片与搜索”下也有相同的选项，Android 应用的“管理”页面下同样如此：*关闭*、可免费用于任何用途且在读取新照片时约占用 0.5 GB 内存的 *轻量（SFace）*，或区分人物效果更好、约占用 1.2 GB 内存且需额外下载 174 MB、其权重仅限非商业用途的 *更准确（ArcFace）*。系统已根据服务器内存预先选好对应选项：3 GB 以下为关闭，8 GB 以下为轻量，8 GB 及以上为 ArcFace。内存会在最后一张新照片处理完成 5 分钟后释放。

设置 `KEPT_HELPERS=off` 后不会自动下载，而是直接使用系统中的程序（`ffmpeg`、`pdftoppm`，以及 `python3`：OpenCV 4.8 或更高版本可用于更精准的人脸识别，4.10 或更高版本还可用于照片文字识别），并可通过 `KEPT_FACES_PYTHON` 指定其他 Python。

### 照片中的文字 {#text-in-photos}

默认关闭，需要你手动开启：*管理 → 照片与搜索*。开启后，KeptBox 会读取照片上写的文字，例如收据、招牌和屏幕截图，让搜索能找到它们。文字在你的服务器上识别，使用与人脸识别相同的 Python 和 OpenCV；设置 `KEPT_FACES=off` 会把人脸识别和文字识别一起关闭。

- 会从 Hugging Face 下载一次，大小为 13 MB，并对照 KeptBox 内置的 SHA-256 进行校验。
- 读取时占用 0.4 至 0.7 GB 内存，不会与人脸识别同时进行，完成后会释放。
- 在四核处理器上，一张照片大约需要一秒，文字多的会更久：照片库很大时要花上几小时，性能较弱的小型机器可能要几天。期间其他人使用服务器时会优先处理。新照片会在加入时读取。
- 只支持用拉丁字母书写的语言。保险库和锁定文件夹里的内容永远不会被读取。
- 再次关闭后，就不会继续读取；但之前读过的文字仍然可以被搜到。

<!-- #endregion faces -->

### 其他磁盘 {#other-disks}

<!-- #region disks -->

最简单的方式是在网页应用中操作：*管理 → 存储空间与备份 → 挂载磁盘*。选择 `/mnt`、`/media`、`/run/media` 或 `/srv` 下的某个文件夹（可用 `KEPT_DISK_ROOTS` 指定其他根目录，多个路径以 `:` 分隔），设置显示方式（作为包含磁盘原有文件的共享文件夹，或为每人各建一个文件夹）、允许谁访问以及是只读还是可写，并为可写用户设置空间上限。对这类磁盘进行写入时，其根目录下会保留一个 `.keptbox` 文件夹，用于存放上传中的文件和该磁盘自己的回收站。这类磁盘上的文件不包含在每晚备份中。请参阅 [ADR 0044](adr/0044-disks-of-their-own.md)。备份位置也是以同样的方式选择的。

主磁盘也在列表中：即运行 KeptBox 的用户的主目录（`~`），不包括隐藏文件夹。也可以在那里新建文件夹。

存放 KeptBox 自身数据的磁盘也可以整个挂载，连同上面已有的一切。其中存放数据的文件夹会被排除：不显示，也不能在它的位置上新建、重命名或删除任何东西。备份位置仍然不能包含数据文件夹，任何磁盘也不能位于其中。

#### 把 WebDAV 服务器或云盘当作磁盘 {#a-webdav-server-or-a-cloud-as-a-disk}

磁盘就是服务器上的一个文件夹。WebDAV 服务器、另一个 KeptBox，或 [rclone](https://rclone.org) 支持的某个云盘，经 rclone 挂载到那里后就成了磁盘。用 `rclone config` 添加远端后，以运行 KeptBox 的用户执行一次：

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

然后在 *管理 → 存储空间与备份* 中挂载 `/mnt/remote`。挂载断开时文件夹是空的，磁盘会显示为未连接，上面的内容不会被当作已删除。对方那边的改动会在 15 分钟内看到，而不是几秒内；大文件夹的列出也比服务器本地磁盘慢。若要每次开机都挂载，请在一个先于 KeptBox 启动的 systemd 服务中运行同样的 `rclone mount`，去掉 `--daemon`。

#### 磁盘与 systemd 服务 {#disks-and-the-systemd-service}

该服务默认只能写入 `/srv/kept`。凡是需要写入的其他磁盘——无论是存放主数据、挂载磁盘还是用于备份——都需要额外授权：运行 `sudo systemctl edit keptbox`，填入你的磁盘路径并添加以下几行，然后重启服务。

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### 通过设置挂载的磁盘 {#disks-from-the-settings}

`KEPT_DISKS` 可以把位于别处的文件夹（例如 `/mnt/hdd/Photos`）显示为某个账户下的顶层文件夹。你可以浏览、预览、下载和共享其中的内容，且不计入存储配额。**通过这种方式设置的磁盘为只读：** KeptBox 绝不会修改其中的任何内容，因此上传、重命名、移动或删除操作都会被拒绝。其他程序在那里所做的更改会在几秒内显示。首次扫描会读取每个文件以计算哈希值，在大容量磁盘上可能需要数小时；扫描期间磁盘可正常使用。如果磁盘未挂载，该文件夹仍会显示在列表中，只是在磁盘重新接回前无法打开里面的文件。请参阅 [ADR 0014](adr/0014-attached-disks.md)。

<!-- #endregion disks -->

### 备份 {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` 用于在*设置 → 文件 → 备份*中向用户提供备份位置：可以是另一块磁盘上的文件夹，也可以是通过 [rclone](https://rclone.org) 连接的云服务。备份到磁盘时，文件会以普通副本的形式保存在 `<target>/<username>/files/` 中，已删除和被更改的文件会在 `.deleted/` 中保留 30 天；是否加密可自行选择。备份到云端时始终加密。

如需备份到云端，请先在服务器上安装 rclone（Docker 镜像已内置），再以运行 KeptBox 的用户身份
运行一次 `rclone config`（使用 Docker 时运行 `docker compose exec kept rclone config`）添加远程存储（这里假设命名为 `mycloud`），然后设置
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`。

只需提供目标位置和口令，即可恢复加密备份（即使在新机器上也可以）：

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

即使备份位置有文件损坏或丢失，其他文件也会照常恢复。恢复后的文件旁边会有一份 `Not brought back.txt`，
列出未能恢复的文件。为避免这种情况，KeptBox 每次备份都会从备份位置读回一部分文件进行检查，
发现文件损坏或丢失就会重新发送，并在“备份”窗口中提示你。

备份位置不支持的文件会被跳过，文件名会列在“备份”窗口中。例如，FAT32 磁盘无法存放超过 4 GB 的文件。
在为 Windows 格式化的磁盘（exFAT、FAT32）上保存普通副本时，文件名不能含有 `:` 或 `?` 等字符。加密备份支持任何文件名。

回收站、旧版本和共享链接不包含在备份中。请参阅
[ADR 0019](adr/0019-encrypted-backup.md)。

<!-- #endregion backup-targets -->

### 丢失两步登录 {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

如果有人同时丢失了手机和恢复代码，可以在服务器上运行 `kept reset-2fa <username>`（按需加上 `--data-dir`，或在容器内执行）。

<!-- #endregion lost-2fa -->

## 8. 故障排查 {#_8-troubleshooting}

<!-- #region troubleshooting -->

**“数据所在磁盘为只读”。** 在 NTFS 上，可能是 Windows 仍将磁盘标记为使用中：请关闭“快速启动”，彻底关闭 Windows，或运行 `chkdsk`。在 ext4 等文件系统上，Linux 在检测到磁盘错误后会将其设为只读：请使用 `fsck` 检查磁盘。

**“数据库已损坏”。** 这通常发生在断电之后。你的文件都是普通文件，不会受到影响。错误提示会给出 `.kept/backups` 中最新的每日副本名称：用它覆盖 `.kept/db.sqlite`，并删除旁边的 `-wal` 和 `-shm` 文件。系统会保留最近七份每日副本。恢复后，一切都会回到备份当天的状态。此后退出登录的设备会恢复登录，删除的链接和应用密码会重新生效。如果你改过密码，备份当天的密码也能再次使用。请逐一检查。

**磁盘已完全占满。** 你依然可以登录：KeptBox 为此预留了 80 MB 空间，在磁盘写满时会临时释放出来。删除文件并清空回收站后，这部分预留空间会重新恢复。

- **“使用通行密钥时，需要通过 HTTPS 和域名打开服务器”**：你正在使用 IP 地址或普通 HTTP 访问。请改用[从外部访问](#3-reaching-it-from-outside)中的任意一种方式。
- **经过代理时，刚登录就立即退出登录**：代理认为连接是 HTTPS 而浏览器用的是 HTTP（或相反）。请检查 `KEPT_PUBLIC_URL`，并确认代理正确发送了 `X-Forwarded-Proto`。
- **重新安装服务器后，Android 应用显示“离线”**：此时它已经是一个新的服务器，应用不会向未知的家庭地址发送任何内容。请在*设置*中退出登录，然后重新登录。
- **经过 nginx 时上传到 1 MB 就停止**：缺少 `client_max_body_size 0`。
- **经过 nginx 时收不到实时更新**：缺少 `proxy_buffering off`。
- **日志中出现“cannot watch every folder”**：目录树非常庞大时，会触及 Linux 监视文件夹数量的上限。可以提高限制（`sudo sysctl fs.inotify.max_user_watches=1048576`）；在此之前，KeptBox 会每 15 分钟检查一次那里的更改。
- **日志中出现“withholding removals”**：大量文件同时消失，KeptBox 为防止只是磁盘未挂载而拒绝将它们从记录中移除。如果这些文件确实是你删除的，等存储恢复后的下一次扫描就会予以确认。请参阅 [ADR 0004](adr/0004-changes-outside-keptbox.md)。
- **“KeptBox 在服务器磁盘上对此没有权限”**：这个文件或文件夹属于服务器上的另一个用户。当其他程序把文件放到那里时就会这样，常见的是以 root 运行的容器（例如音乐下载器）。把它们的所有权交给运行 KeptBox 的用户，使用 Docker 时默认是 uid 1000（除非 `KEPT_UID` 另有设置）：`sudo chown -R 1000:1000 /path/to/the/folder`。为避免再次出现，请让那个容器也以同一用户运行（在其 compose 文件中写 `user: "1000:1000"`，或设置它的 `PUID` 和 `PGID`）。
- **硬盘一直不休眠**：没人使用时，KeptBox 除了每天全面检查一次外，不会去打扰磁盘。如果 `KEPT_SCAN_INTERVAL` 设成了很短的时间，请将其移除。磁盘池（如 Unraid 共享目录、mergerfs）不会主动报告更改，
  所以 KeptBox 会每 15 分钟检查一次，但只在有人使用 KeptBox 时才检查。如果所有更改都通过磁盘池或 KeptBox 进行，
  设为 `KEPT_SCAN_INTERVAL=24h` 就够了。硬盘何时休眠由系统设置，
  例如可以用 `hdparm -S` 设置。备份或其他程序也可能会让硬盘一直不休眠。
- **每次打开 KeptBox 都会唤醒硬盘**：这是因为数据库在这块硬盘上。如果机器里有 SSD，请把数据库移到 SSD 上
  （使用 `KEPT_FAST_DIR`，请参阅[选择磁盘](#which-disk)）。
- **“服务器磁盘空间即将用完”**：当剩余可用空间不足 512 MB 时，服务器会拒绝上传，以保证数据库始终能够正常写入。
- 使用 `docker compose logs -f` 或 `journalctl -u keptbox -f` 查看日志。

<!-- #endregion troubleshooting -->
