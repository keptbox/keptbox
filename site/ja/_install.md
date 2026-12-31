# KeptBox のインストール

KeptBox は単独で動くプログラムで、ほかにサービスを立ち上げる必要はありません。Raspberry Pi 4 やメモリ 1 GB の VPS があれば十分です。ファイルはデータフォルダに通常のファイルとして保存されます。

- [1. 起動する](#1-start-it): Docker、またはバイナリと systemd
- [2. 最初の設定](#2-first-steps)
- [3. 外部からアクセスする](#3-reaching-it-from-outside): Tailscale、Cloudflare Tunnel、Caddy、nginx
- [4. ファイルマネージャーや rclone を接続する (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. バックアップ](#5-backups)
- [6. アップデートとロールバック](#6-updating-and-rolling-back)
- [7. 設定](#7-settings)
- [8. トラブルシューティング](#8-troubleshooting)

## 1. 起動する {#_1-start-it}

### Docker を使う（推奨） {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # または: podman compose up -d
```

`http://<this machine>:8080` を開きます。ファイルは `./data/files/<username>/` に保存されます。

サーバーは `./data` の所有者として動作し、root では実行されません。Docker が root 所有で新しく作成したフォルダは、初回起動時に uid 1000 へ所有権が移されます（変更したい場合は `KEPT_UID` と `KEPT_GID` を指定します）。root 所有のまま既にファイルが入っている `./data` は起動が拒否されるため、`sudo chown -R` で適切なユーザーに所有権を変更してください。

rootless Podman（Fedora など）を使う場合は、`kept` サービスに 2 つ設定を追加します。1 つ目はボリュームの末尾に `:Z` を付けること（`- ./data:/data:Z`）。これがないと SELinux によってコンテナから `./data` にアクセスできません。2 つ目は `userns_mode: keep-id` です。これを指定するとサーバーがあなたのユーザー権限で動き、`./data` 内のファイルが Podman 内部だけの番号ではなく自分の所有のままになります。`podman-compose up -d` でも同じファイルが使われます。

compose.yml は、Linux が別のディスクをマウントする `/mnt` と `/media` もマウントします。ディスクが複数ある場合、セットアップの最初のページでファイルの保存先を選べるようになり、選んだディスクの `keptbox` フォルダに保存されます（`./data` にはその場所を指す小さなファイルだけが残ります）。KeptBox が書き込めるよう、ディスク側のフォルダの所有者を KeptBox の実行ユーザー（`KEPT_UID` を指定していなければ uid 1000）に変更してください。SELinux 環境（Fedora など）でこれらのディスクをコンテナから見えるようにするには、`kept` サービスに `security_opt: [label=disable]` を設定します。`/mnt` には絶対に `:Z` を付けないでください。ディスク全体のラベルが書き換わってしまいます。すべてを `./data` に収めたい場合は、その 2 行を削除してください。

<!-- #endregion docker -->

### Docker を使わない（systemd） {#without-docker-systemd}

<!-- #region systemd -->

お使いのマシン（64 ビット版の PC または Raspberry Pi）向けの最新[リリース](https://github.com/keptbox/keptbox/releases/latest)を取得し、検証したうえで `kept` として保存します。

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

次に、専用ユーザーを作成してサービスとして登録します。

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> このユニットは、Tailscale やリバースプロキシの背後で使うことを前提に `127.0.0.1:8080` で待ち受けます。同じネットワーク内の他のマシンから KeptBox に接続したい場合は、`KEPT_LISTEN` を `:8080` に変更してください。`sudo systemctl edit keptbox` を実行して以下の 2 行を追加し、サービスを再起動します。

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

このサービスはサンドボックス化されており、書き込みできるのは `/srv/kept` のみです。他のディスクを使う場合は、[ディスクと systemd サービス](#disks-and-the-systemd-service)を参照してください。

<!-- #endregion systemd -->

### 使用するディスクの選び方 {#which-disk}

<!-- #region which-disk -->

KeptBox は、ファイル本体、古いバージョン、データベースのすべてを 1 つのフォルダにまとめて保存します。デフォルトでは、プログラムを実行しているディスク上の `./data` です。そこが容量の小さいディスクやメモリーカードで、より大きなディスクが接続されている場合は、大きい方のディスクにデータを置いてください。カードの劣化を防ぐことにもなります。

既存のサーバーを `/mnt/hdd/keptbox` フォルダへ移動するには、サーバーを停止してから以下を実行します。Docker の場合:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

systemd サービスの場合（移動先のフォルダはユーザー `kept` の所有にしておき、サービスに[書き込み権限を許可](#disks-and-the-systemd-service)しておく必要があります）:

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

このコマンドは空き容量を確認し、すべてのデータをコピーして 1 バイトずつ照合したうえで切り替えます。起動コマンドは変わりません。`./data` に新しい場所を指す小さなファイルが残ります。元のコピーは、`kept move --remove-old` で削除するまでそのまま残ります。複数のディスクがある新しいサーバーでは、`--data-dir` や `KEPT_DATA_DIR` で保存先を指定していない限り、Web アプリの最初のページでデータの保存先を尋ねられます。`KEPT_ASK_DISK=true` を設定すると、フォルダを指定していてもその場所を初期値として尋ねるようになります。Docker イメージではこの設定が有効になっており、`/data` を初期値として compose.yml がマウントするディスクから選択できます。

| ファイルシステム | 利用可否 | 知っておくこと |
| --- | --- | --- |
| ext4、xfs、btrfs、ZFS | 推奨（最適） | 所有者、パーミッション、ジャーナルに対応しています |
| NTFS | 利用可 | Windows と共有するディスクに向いています。所有者の概念がないため、マシンにサインインできる人なら誰でもファイルを読めます。Linux の両ドライバ（`ntfs3` と `ntfs-3g`）で動作確認済みです |
| exFAT | やむを得ない場合のみ | 所有者もジャーナルもないため、停電やディスクの取り外しで破損するおそれがあります |
| FAT32 | 不可 | 4 GB を超えるファイルを保存できません |
| NFS、SMB などのネットワークドライブ | 不可 | データベースがファイルロックに依存できないため、破損するおそれがあります |

KeptBox はデータベースを開くときにディスクの動作を自動でテストします。高速モードに対応していないディスクでは低速モードに切り替わり、その旨がログに出力されます。

**起動時にディスクをマウントする。** パスが変わらないよう、`UUID=` と `nofail` を指定して `/etc/fstab` に追加しておきます。ディスクが見つからない場合、KeptBox は理由を表示して起動せず、代わりに空のサーバーを作ってしまうことはありません。systemd サービスの場合は接続を試み続け、ディスクが利用可能になり次第起動します。別のパスにマウントし直された場合は、`kept move --found /new/path/keptbox` を実行してください。

**サーバーの稼働中にディスクが外れた場合**でも、データは失われません。アプリや Web ページにはディスクが利用できないことが表示され、システムディスクに書き込まれることもなく、ディスクが戻ればそのまま再開します。

**データベースは SSD に、ファイルはハードディスクに（任意）。** ディスクが 1 台だけの場合や、大容量のディスクに KeptBox のデータをすべてまとめている場合は、
この設定は不要です。これまでどおり、すべてデータフォルダに保存されます。両方ある場合は、`KEPT_FAST_DIR` に SSD 上のフォルダを指定し、サーバーを再起動してください。
KeptBox はまずデータベースを、次に写真のサムネイルを SSD に移します。ファイルは元の場所に残ります。
一覧の表示や検索、写真の閲覧には SSD を使うので、誰かがファイルを開くまでハードディスクはスリープしたままです。

Docker の場合は、`compose.yml` に次のように記述します。

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

systemd サービスの場合は、`sudo install -d -o kept -g kept /ssd/keptbox` でフォルダを作成して実行ユーザーを所有者にします。次に
`sudo systemctl edit keptbox` を実行し、次の行を追加します。

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

サムネイルに必要な容量は写真 1 枚あたり約 0.5 MB、1 万枚で約 5 GB です。データベースの日次コピーはファイルと同じディスクに保存されるので、
ディスクが 1 台故障してもデータベースとコピーを同時に失うことはありません。

- 2 つのフォルダはセットです。手動でコピーするときはサーバーを停止し、両方をコピーしてください。コピーしたサーバーを元のサーバーと同時に使う場合は、
  `KEPT_FAST_DIR` に SSD 上のフォルダのコピーを指定してください。元のデータベースを指定すると、コピーしたサーバーは起動しません。
- 設定を削除しても、データベースは移動先に残ります。`KEPT_FAST_DIR=off` にするとデータフォルダに戻り、
  別のフォルダを指定するとそこに移ります。
- フォルダが見つからない場合、KeptBox は理由を表示して起動を中止します。空のデータベースで起動することはありません。
- この設定に対応していない古いバージョンに戻す前に、一度 `KEPT_FAST_DIR=off` で起動してください。
- SSD が使えなくなっても、ファイルとデータベースの日次コピーはもう一方のディスクに残っています。KeptBox を停止し、データフォルダ内の
  `.kept/fast` を削除して、`.kept/backups` 内の最新のファイルを `.kept/db.sqlite` にコピーします。`KEPT_FAST_DIR` に
  新しい SSD 上のフォルダを指定するか、設定を外して再起動してください。アカウント、共有、設定はコピーを作成した日の状態に戻ります。
  KeptBox 付属の PostgreSQL を使っている場合は、`.kept/database` も削除し、
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite` でコピーからファイルを作成してください。管理ページで再び PostgreSQL を選べます。

**複数のディスクを 1 つにまとめる。** KeptBox は 1 つのフォルダを使うため、LVM、btrfs、ZFS などの Linux の機能でディスクをまとめます。ミラー構成にすれば、使える容量は半分になりますが、1 台故障してもデータを失わずに済みます。ミラーなしで連結すると、1 台の故障ですべてのデータを失う可能性があります。なお、ミラーはバックアップの代わりにはなりません。`mergerfs` や Unraid の共有領域（`/mnt/user`）はファイルの保存には適していますが、データベースの保存には向きません。ここにデータを置く場合は、`KEPT_FAST_DIR` でデータベースの保存先をキャッシュか SSD に指定してください。

<!-- #endregion which-disk -->

## 2. 最初の設定 {#_2-first-steps}

<!-- #region first-steps -->

1. アドレスを開きます。初回アクセス時に**管理者アカウントの作成**を求められ、続いて写真の中の顔の検出方法を選びます（サーバーのメモリに応じた選択肢があらかじめ選ばれています）。
2. *設定 → アカウント → 管理 → ユーザー → ユーザーを追加*から、利用するユーザーを追加します。必要に応じて容量上限も設定できます。招待なしに自分でアカウント登録することはできません。
3. 任意: **パスキー**（*設定 → アカウント → パスキー*）を追加すると、指紋やスマートフォンでサインインできます。これにはドメイン名と HTTPS が必要です。詳しくは[外部からアクセスする](#3-reaching-it-from-outside)をご覧ください。

ファイルマネージャー、rsync、SMB など他の手段で `data/files/<username>/` にコピーしたファイルは、数秒以内に反映され、追加したディスクに置いたファイルも同様です。フォルダ自体がネットワーク共有（NFS、SMB）である場合、KeptBox は 15 分ごとに変更を確認します。

<!-- #endregion first-steps -->

## 3. 外部からアクセスする {#_3-reaching-it-from-outside}

<!-- #region outside -->

自宅ネットワーク内であれば、通常の `http://192.168.x.x:8080` で次の 2 つ以外のすべての機能が使えます。

- **パスキー**: ブラウザーの仕様上、HTTPS のドメイン名（または `localhost`）でのみ利用できます。
- **Windows エクスプローラーからの WebDAV**: Windows は HTTPS 経由でしかパスワードを送信しません。

外出先からのアクセスや HTTPS 化には、次のいずれかの方法を選んでください。

> [!NOTE]
> ブラウザーが一度でも HTTPS で KeptBox に接続すると、KeptBox はそのホスト名に対して今後 1 年間は通常の `http://` を使わないよう指示します（HSTS）。後から同じホスト名を通常の HTTP に戻しても、それらのブラウザーからは開けなくなります。通常の HTTP を使う場合は別のホスト名（または IP アドレス）を使ってください。同じドメイン内の他のホスト名には影響しません。

> [!WARNING]
> 以下の方法はどれも `KEPT_TRUST_PROXY=true` を設定します。これにより、KeptBox はリクエストの送信元についてプロキシが伝える情報を信頼します。プロキシ以外からアクセスできないようにしてください。`compose.yml` では `ports: ["127.0.0.1:8080:8080"]`、Docker を使わない場合は `KEPT_LISTEN=127.0.0.1:8080` を指定します。開いたままにしておくと、同じネットワーク上の誰でもそのヘッダーを自分で書き込めるようになり、パスワードを間違えたあとの待機時間を回避できてしまいます。
> スマートフォンから自宅のアドレスへ直接接続する場合、ネットワーク上でポートを開けておく必要があります。その場合は、同じネットワーク上に誰がいるかを意識してください。

### Tailscale（最も簡単・プライベート） {#tailscale-simplest-private}

自分のデバイスからしかアクセスできず、ポート開放も不要です。Tailscale の管理コンソールで MagicDNS と HTTPS 証明書を有効にし、サーバーで次を実行します。

```sh
tailscale serve --bg 8080
```

これで、お使いのデバイスから通常の HTTPS ポートで `https://<machine>.<tailnet>.ts.net` にアクセスできるようになります。アドレスに `:8080` は付けず、Tailscale IP も使いません（ポート番号を付けると KeptBox の通常 HTTP に接続してしまい、ブラウザーに `ERR_SSL_PROTOCOL_ERROR` が表示されます）。公開状態は `tailscale serve status` で確認できます。次の環境変数を設定してください。

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel（公開・ポート開放不要） {#cloudflare-tunnel-public-no-open-ports}

`cloudflared` で `http://localhost:8080` へのトンネルを作成し、ホスト名を割り当てます。`KEPT_TRUST_PROXY=true` と `KEPT_PUBLIC_URL=https://your.hostname` を設定してください。

> [!NOTE]
> Cloudflare の無料プランでは、1 回のリクエストの上限が 100 MB です。Web アプリからのアップロードは 32 MB ずつ分割して送信されるため影響ありませんが、100 MB を超える単一の WebDAV アップロードはトンネル経由では失敗します。その場合は Web アプリか Tailscale を使ってください。

### 独自ドメインと Caddy {#your-own-domain-with-caddy}

Caddy は証明書を自動で取得・更新します。独自ドメインの DNS をサーバーに向け、ポート 80 と 443 を開放したら、[`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile) を使ってください。

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

`KEPT_TRUST_PROXY=true` と `KEPT_PUBLIC_URL=https://kept.example.com` を設定します。

### 独自ドメインと nginx {#your-own-domain-with-nginx}

[`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf) を使ってください。nginx のデフォルト設定はファイルサーバーに向いていないため、このファイルにある次の設定が重要になります。

| 設定 | 理由 |
|---|---|
| `client_max_body_size 0` | デフォルト値（1 MB）のままだと、ほとんどのアップロードが拒否されます |
| `proxy_request_buffering off` | プロキシに一時保存せず、アップロードをそのままストリーミングします |
| `proxy_buffering off` | ライブ更新とダウンロードをストリーミングします |
| `proxy_read_timeout 1h` | 長時間のアップロードや、待機中のライブ更新接続を維持します |
| `proxy_set_header Host $host` | パスキーやリンク生成に実際のホスト名が必要です |
| `proxy_set_header X-Forwarded-Proto $scheme` | セキュア Cookie やパスキーで HTTPS 接続であることを正しく認識させるためです |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox が誰からのアクセスかを知るためです。パスワードの推測を遅くし、自宅にいるスマートフォンと遠くにいるスマートフォンを見分けます |

`KEPT_TRUST_PROXY=true` と `KEPT_PUBLIC_URL=https://kept.example.com` を設定します。

どちらの設定も、稼働中のサーバーの前段に置いてテスト済みです（Web と WebDAV での 200 MB アップロード、ライブ更新、セキュア Cookie、パスキー、偽装した `X-Forwarded-For` 環境下での正しいクライアントアドレス取得）。

<!-- #endregion outside -->

## 4. ファイルマネージャーや rclone を接続する (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

*設定 → ファイル → アプリパスワード (WebDAV)* で、デバイスごとにパスワードを作成します。サーバーアドレス（`https://…/dav/`）、ユーザー名、パスワードが表示されます。アカウントのパスワードは WebDAV では使えません。

- **Windows:** エクスプローラー → PC → ネットワーク ドライブの割り当て → 「Web サイトに接続…」。HTTPS のみ対応しています。
- **macOS:** Finder → 移動 → サーバへ接続 (⌘K)。
- **Linux:** Dolphin では `webdavs://host/dav/`、Nautilus の*他の場所*では `davs://host/dav/`。
- **rclone:** `rclone config` → WebDAV → ベンダー **`owncloud`**。このベンダーを選ぶとファイルの更新日時が保持され、変更されたファイルも確実に検出されます。「other」を選ぶとサイズだけで比較されます。

WebDAV 経由で削除したファイルはごみ箱に移動するため、クライアント側で誤って消しても元に戻せます。

<!-- #endregion webdav -->

## 5. バックアップ {#_5-backups}

<!-- #region backups -->

データフォルダ全体をバックアップしてください。ここにはファイル（`files/`）と KeptBox の状態（`.kept/`: データベース、古いバージョン、ごみ箱）が入っています。

1. KeptBox の稼働中でも安全に取れる、整合性のあるデータベースのコピーを作成します。
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   コピーのパス（`.kept/backups/` 内）が表示されます。
2. その後、restic などのバックアップツールでデータフォルダをコピーします。
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

ファイルは通常のファイルなので、任意のツールでファイル単体だけを復元することもできます。全体を復元するには、KeptBox を停止してデータフォルダを戻し、`.kept/db.sqlite` を手順 1 のコピーで置き換えます（`KEPT_FAST_DIR` を使っている場合は `.kept/fast` も削除してください）。PostgreSQL の場合、コピーは `.keptdump.gz` ファイルになります。空のデータベースへ `kept database copy --from <copy> --to postgres://…` で復元してください。

<!-- #endregion backups -->

### Web アプリからのバックアップ {#backups-from-the-web-app}

<!-- #region backups-web -->

管理者が *管理 → ストレージとバックアップ* で保存先（このサーバー上の別ディスク、または [rclone](https://rclone.org) が対応する約 70 種類のクラウドサービス）を追加します。その後、各ユーザーが *設定 → ファイル → バックアップ* で自分のバックアップをオンにし、保存先を選びます。バックアップは管理者が指定した時刻（未変更ならサーバーのローカル時刻で 03:00）に毎晩実行され、新規または変更されたファイルだけが送信されます。「バックアップ」ウィンドウでは、各保存先の空き容量や実行状況を確認できます。

**ディスク上の場合**、バックアップは KeptBox なしでも開ける通常のファイルとして保存され、削除・変更されたファイルは 30 日間保持されます。暗号化するかは選択できます。**クラウド上の場合**、あなただけが知るパスフレーズで常に暗号化されます。

**その他のクラウド。** サーバー上で KeptBox の実行ユーザーとして `rclone config` を一度実行しておくと、そのサービスが
「管理 → ストレージとバックアップ → クラウドサービス」に表示されます。rclone がサービスと直接通信するため、
ディスクとしてマウントする必要はありません。サーバーにブラウザーがない場合は、rclone にブラウザーを使うか聞かれたら `n` と答えてください。
ブラウザーのあるパソコンで実行するコマンドが表示されます。

**Docker を使う場合**は、イメージに rclone が含まれています。`compose.yml` があるフォルダで次を実行します。

```sh
docker compose exec kept rclone config
```

別の方法（CasaOS、Umbrel、`docker run`）で起動した場合は、`docker exec -it <container> rclone config` を実行します。
サービスへのサインイン情報を含む設定はデータフォルダ内の `.kept/rclone` に保存されるので、
イメージを更新しても `kept move` で移動しても失われません。

既存の rclone の設定を使うには、`rclone.conf` が入っている**フォルダ**ごとマウントし、
次のようにファイルの場所を指定します。

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

KeptBox の実行ユーザー（`KEPT_UID` を指定していなければ uid 1000）がそのフォルダに書き込めるようにしてください。
rclone はサインイン情報を更新するたびに、古いファイルを新しいものに置き換えます。
ファイルだけをマウントすると置き換えられず、サインインの有効期限が切れた時点でバックアップが止まります。

**ファイルを取り戻す。** 「バックアップ」ウィンドウで「取り戻す」を選び、日付を指定します。ファイルはマイファイル内に新しいフォルダとして復元され、今あるファイルは変更されません。新しいサーバーや再インストール後は、同じ保存先を追加して「バックアップ」ウィンドウを開き、「以前のバックアップを取り戻す」を選んでパスフレーズを入力します。クラウド上のバックアップはパスフレーズがないと開けません。このサーバーとは別の場所に必ず保管してください。
ディスクに暗号化せずにコピーした場合は、パスフレーズは不要です。再インストール後も、ファイルはそのディスクの `<your username>/files` フォルダにあるので、
そこから手動でコピーして戻せます。KeptBox はそのフォルダをそのまま残し、新しいアカウントのバックアップは同じ場所の別のフォルダに保存します。

ファイルのバックアップには、アカウント、共有、ごみ箱、古いバージョンは含まれません。これらも守るには、データベースのコピー（`kept backup`）もあわせて保管してください。

<!-- #endregion backups-web -->

## 6. アップデートとロールバック {#_6-updating-and-rolling-back}

<!-- #region updating -->

KeptBox は 1 日に 1 回、新しいリリースが出ているか GitHub に確認します（セットアップ時や管理ページでオフにした場合、または `KEPT_UPDATE_URL=off` で起動した場合を除く）。サーバーの情報が送信されることはありません。GitHub 側に見えるのは、どこかのサーバーから問い合わせがあったことと、その接続元アドレスだけです。新しいバージョンがあると、管理者にはサイドバー下部のバージョン横に控えめな案内が表示され、*管理 → サーバー → 更新* でも確認できます。セキュリティ修正の場合に限り、すべてのページ上部にバナーが表示されます。KeptBox に組み込まれた鍵で署名されたリリースだけが信頼されます。

Docker の場合は、`compose.yml` のある場所でイメージを更新します。

```sh
docker compose pull && docker compose up -d
```

Docker を使わず、KeptBox の実行ユーザーがプログラム本体を置き換えられる環境では、管理ページの**今すぐアップデート**からパスワードを入力すると、自動でインストールして再起動します。上記の systemd ユニットでは、意図的にこれができないようになっています（プログラムは root 所有で、サービスが書き込めるのはデータ領域のみのため）。その場合は、管理ページに代わりに次のコマンドが表示されます。

```sh
sudo kept update --check    # 新しいリリースがあるかどうかだけを確認
sudo kept update
sudo systemctl restart keptbox
```

アップデートではいくつバージョンを飛ばしても構いません。データベースを変更する前に、KeptBox は `.kept/backups/db-v<old version>-<time>.sqlite` にコピーを保存します。新しいバージョンで書き込んだデータベースは、古いバージョンでは開けません（サーバーは起動を拒否します）。

Docker でロールバックするには、KeptBox を停止して上記のバックアップを `.kept/db.sqlite` に上書きコピーし、前のイメージで起動します。

`kept update` は新しいリリースだけをインストールします。新しいビルドをテストしてから古いものを置き換え、古いバイナリも隣に残します。サーバーの再起動は自動では行いません。インターネットに接続できないサーバー向けには、`--from` で別のマニフェスト（ローカルファイルも可）を指定できます。

Docker なしで元に戻すには、まずサーバーを停止します。

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # root が戻したファイルの所有者をサービス用ユーザーに戻す
sudo systemctl start keptbox
```

新しいバージョンでデータベースがアップグレードされていた場合、コマンドは停止して理由を説明します。アップグレード前のコピーに戻すには `--restore-database` を付けて実行してください。このとき、それ以降に変更されたアカウント・共有・設定も元に戻ります。ただし、その間にサインアウトさせたデバイスはサインアウトしたままで、削除したアプリパスワードやリンクも使えないままです。
フォルダの共有から外した人も、引き続きそのフォルダにアクセスできません。パスワードは現在のままです。
その間にロックされたフォルダに移した写真は元の場所に戻るので、もう一度移してください。
それ以降に追加されたファイルはディスクに残り、次回のスキャンで見つかります。現在のデータベースは `.before-rollback-<time>` として隣に保存されます。

データベースのコピーを手作業で戻した場合は、デバイス、リンク、パスワードも含め、すべてがコピーを作成した日の状態に戻ります。
起動後にこれらを確認してください。

1 つのデータフォルダで 2 つのサーバーを同時に動かすことはできません。2 つ目は起動を拒否します。

<!-- #endregion updating -->

## 7. 設定 {#_7-settings}

<!-- #region settings -->

すべての設定にはそのまま使えるデフォルト値があります。環境変数で設定してください（コマンドラインフラグは `kept serve -h` で確認できます）。

スイッチには `on` と `off`、または `true`、`false`、`yes`、`no`、`1`、`0` を指定できます。サーバーは起動時に、読み取れなかった設定と代わりに使う値を表示します。何かを削除する時期を決める `KEPT_TRASH_DAYS` と `KEPT_VERSION_DAYS` の 2 つだけは、数値になるまで起動を停止します。

| 変数 | デフォルト | 意味 |
|---|---|---|
| `KEPT_DATA_DIR` | `./data`（Docker では `/data`） | ファイルと状態の保存先 |
| `KEPT_FAST_DIR` | — | データベースとサムネイルを保存する高速ディスク（SSD）上のフォルダ。ファイルはデータフォルダに残る。`off` でデータベースとサムネイルも元に戻る（[使用するディスクの選び方](#which-disk)を参照） |
| `KEPT_LISTEN` | `:8080` | 待ち受けアドレスとポート |
| `KEPT_TRUST_PROXY` | `false` | リバースプロキシからの `X-Forwarded-*` を信頼する |
| `KEPT_PUBLIC_URL` | — | 外部公開アドレス（例: `https://kept.example.com`）。Cookie やパスキーで HTTPS として扱われます |
| `KEPT_SCAN_INTERVAL` | `auto` | KeptBox の外で行われた変更がないか全体を確認する。`auto`: 全体は 1 日 1 回、変更を監視できない場所は 15 分ごとに確認する。対象はネットワーク共有とディスクプール（ディスクプールは誰かが KeptBox を使っている間のみ）。または `12h` のような時間指定（`0` = 確認しない） |
| `KEPT_WATCH` | `true` | データフォルダ内と追加したディスク上の変更を数秒以内に検出する |
| `KEPT_PREVIEW_WORKERS` | 最大 4（CPU 数と同じ。メモリ 4 GB 未満では CPU 数の半分で 2〜4） | サムネイル生成やアーカイブ一覧取得の同時実行数 |
| `KEPT_VERSION_DAYS` | `90` | 古いファイルバージョンの保持日数（ファイルごとに最新 3 件は常に保持、`0` = 無期限） |
| `KEPT_TRASH_DAYS` | `30` | ごみ箱の項目を自動削除するまでの日数（`0` = 削除しない） |
| `KEPT_DISKS` | — | サーバー上の別フォルダを 1 つのアカウントに読み取り専用で表示（例: `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb`。[他のディスク](#other-disks)を参照） |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Web アプリでディスクやバックアップフォルダを選択できる場所 |
| `KEPT_BACKUP_TARGETS` | — | ユーザーが暗号化バックアップを送れる場所（例: `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox`。[バックアップ](#backup)を参照） |
| `KEPT_UPDATE_URL` | GitHub のリリースマニフェスト | 1 日 1 回最新リリースを確認する先。`off` で確認しない。管理者が Web アプリからオフにすることも可能 |
| `KEPT_DROPBOX_APP_KEY` | — | Dropbox からファイルを取り込むための Dropbox アプリキー（設定、ファイルを取り込む）。キーのみ必要で、サインインは PKCE を使いユーザーが Dropbox に表示されたコードを貼り付ける仕組みのため、シークレットやリダイレクトアドレスは設定しません（ADR 0037）。`files.content.read` と `files.metadata.read` を持つスコープ付きアプリを登録してください |
| `KEPT_FACES` | Python と OpenCV がある環境ではオン | `off` にすると写真内の顔検出を無効化 |
| `KEPT_DATABASE` | — | 空欄: データフォルダ内の SQLite。または `postgres://user:password@host/name`（[SQLite の代わりに PostgreSQL を使う](#postgresql-instead-of-sqlite)を参照） |
| `KEPT_HELPERS` | オン（Linux、x86-64） | `off`: 専用の ffmpeg、Python、OpenCV を自動取得しない（[顔検出と動画・PDF のサムネイル](#faces-and-pictures-of-videos-and-pdfs)を参照） |
| `KEPT_FACES_PYTHON` | 自動取得したもの、なければ `python3` | 顔検出に使う Python |
| `KEPT_FRAMES` | ffmpeg/pdftoppm がある環境ではオン | `off` にすると動画や PDF のプレビュー画像生成を無効化 |
| `KEPT_LOG_LEVEL` | `info` | `debug`、`info`、`warn`、`error` |
| `KEPT_LOG_FORMAT` | `text` | `text` または `json` |

<!-- #endregion settings -->

### SQLite の代わりに PostgreSQL を使う {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

デフォルトの SQLite は追加設定が不要で、家族や小規模なオフィスには十分です。PostgreSQL は大人数で同時に使う場合や、すでに運用している環境に向いています。

**KeptBox でセットアップする。** PostgreSQL がインストールされている環境では、セットアップ時（または後から管理ページ）で PostgreSQL を選び、「KeptBox でセットアップする」のままにしておけば、入力は不要です。KeptBox がデータフォルダ内の `.kept/postgres` にデータベースを作成し、本体と一緒に起動・停止します。接続も他のユーザーが開けないフォルダ内のソケットだけを使うため、ネットワーク上では待ち受けません。毎日他のデータベースバックアップと一緒に `.kept/backups/` にコピーされます。Docker イメージには PostgreSQL 17 が同梱されています。別のマシンではシステムのパッケージでインストールし（Debian / Ubuntu は `sudo apt install postgresql`、Fedora は `sudo dnf install postgresql-server`）、「再確認」を押してください。KeptBox も PostgreSQL も root では動作しないため、KeptBox は専用ユーザーで実行してください（systemd ユニットと Docker イメージはそうなっています）。ログは `.kept/postgres.log` に出力されます。

データベースは作成時の PostgreSQL メジャーバージョンのまま維持されます。システムに新しいバージョンが導入されても古いバージョンが隣に残るか（Debian / Ubuntu はこの方式です）、起動時に KeptBox が必要なバージョンを案内します。PostgreSQL のプログラムが通常と異なる場所にある場合は `KEPT_POSTGRES_BIN` でフォルダを指定してください。データフォルダを別のマシンにコピーするときは、必ず先にサーバーを停止してください。稼働中にコピーしたデータベースフォルダはバックアップになりません（`.kept/backups/` の日次コピーがバックアップです）。

**既存の PostgreSQL を使う。** すでに PostgreSQL を運用・バックアップしている場合や、別マシンにデータベースを置きたい場合は、KeptBox 専用の空のデータベースを用意します（同じマシン上で応答するサーバーがあれば、セットアップ時に自動入力されます）。

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

あとは Web アプリから選びます。最初のアカウント作成前に、それぞれの用途の説明とともに選択画面が表示されます。KeptBox はアドレスへ接続をテストし、問題なければ `.kept/database`（実行ユーザーのみ読み取り可能）に保存します。あるいはサーバー起動時に指定することもでき、その場合は起動時の指定が優先されてセットアップ画面では尋ねられません。

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

ファイル本体はデータフォルダに残り、アカウント・共有・設定だけが PostgreSQL に入ります。データフォルダとデータベースは初回起動時に紐づけられるため、別のフォルダのデータベースや、以前データベースがあった場所に空のデータベースを当てると、メッセージを表示して起動を停止します（`--new-data` で新しく紐づけ直せます）。

後から SQLite と PostgreSQL の間で移行するには、管理ページの「サーバー → データベース」からパスワードを入力して行います。サーバーが再起動し、リクエストを受け付けない状態で全データをコピーし、すべてのテーブルを検証したうえでコピー先に切り替えます。元のデータベースは変更されません（SQLite のファイルは `.kept/backups/` へ移動します）。失敗した場合は元のデータベースが使われ続け、管理ページに理由が表示されます。`KEPT_DATABASE` を設定している場合は、そちらの設定を変更してください。あるいはサーバーを停止した状態で以下を実行することもできます（移行元は変更されず、全テーブルが検証されます）。

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite から PostgreSQL へ
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL から SQLite へ
```

その後、`KEPT_DATABASE` を付けて（または外して）起動します。SQLite に戻す場合は新しいファイルを `.kept/db.sqlite` に配置してください。ファイル内容の検索インデックスは次回起動時にファイルから再読み込みされます。PostgreSQL では、アップグレード前のバックアップ、日次コピー、`kept backup` はいずれも KeptBox 自身が書き出す `.keptdump.gz` ファイルになります（`pg_dump` は不要です）。

<!-- #endregion postgres -->

### 顔検出と動画・PDF のサムネイル {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

追加のインストールは不要です。x86-64 版の Linux では、初回起動時に KeptBox が必要なツール一式（OpenCV・PDFium 付きの専用 Python、および ffmpeg）をデータフォルダ（`.kept/helpers`、取得サイズ約 185 MB）へ一度だけダウンロードします。各ファイルは KeptBox に組み込まれた SHA-256 と照合されます（ADR 0041）。ダウンロード完了前やオフライン環境でも他の機能は通常どおり使え、1 時間ごとに再試行されます。Docker イメージにはあらかじめ同梱されています。

Docker を使わない Raspberry Pi（arm64）では自動取得を行わないため、システムのパッケージをインストールして KeptBox を再起動してください: `sudo apt install ffmpeg poppler-utils python3-opencv`。

セットアップ時に顔の検出方法を確認され、管理ページの *写真と検索*、および Android アプリの「管理」でも同じ選択肢を選べます。*オフ*、あらゆる用途で自由に使える *軽量（SFace）*（新しい写真の読み込み中に約 0.5 GB のメモリを使用）、人物の見分け精度がより高い *より正確（ArcFace）*（約 1.2 GB のメモリと追加で 174 MB のダウンロードが必要、重みデータは非商用利用のみ）から選べます。サーバーのメモリに応じた選択肢があらかじめ選ばれています（3 GB 未満はオフ、8 GB 未満は軽量、8 GB 以上は ArcFace）。メモリは最後の新しい写真の処理から 5 分後に解放されます。

`KEPT_HELPERS=off` を指定すると自動取得を行わず、システムにインストール済みのツールを使います（`ffmpeg`、`pdftoppm`、より高精度な顔検出には OpenCV 4.8 以降、テキストには 4.10 以降の `python3`）。別の Python を使いたい場合は `KEPT_FACES_PYTHON` で指定できます。

### 写真の中のテキスト {#text-in-photos}

初期状態ではオフになっており、*管理 → 写真と検索* でオンにできます。オンにすると、KeptBox はレシート、看板、スクリーンショットなど写真に写った文字を読み取り、検索で見つけられるようになります。読み取りはサーバー上で行われ、顔検出と同じ Python と OpenCV を使います。`KEPT_FACES=off` にすると両方とも無効になります。

- 初回に Hugging Face から 13 MB を取得し、KeptBox に組み込まれた SHA-256 で確認します。
- 読み取り中は 0.4〜0.7 GB のメモリを使用します（顔検出とは同時に動かず、終了後に解放されます）。
- 写真 1 枚あたり 4 コアで 1 秒ほど、文字が多いとそれ以上かかります。写真が多いと数時間、小さなサーバーでは数日かかることがあります。その間も、使っている人の操作が優先されます。新しい写真は追加されるたびに読み取られます。
- ラテン文字で書かれた言語にのみ対応しています。金庫とロックされたフォルダは読み取られません。
- 再びオフにするとそれ以上は読み取られませんが、すでに読み取った内容は検索で見つかります。

<!-- #endregion faces -->

### 他のディスク {#other-disks}

<!-- #region disks -->

一番簡単なのは Web アプリの *管理 → ストレージとバックアップ → ディスクを接続* から設定する方法です。`/mnt`、`/media`、`/run/media`、`/srv` 配下のフォルダを選び（他の場所を追加するには `KEPT_DISK_ROOTS` に `:` 区切りで指定します）、表示方法（ディスク内のファイルをそのまま見せる 1 つの共有フォルダにするか、ユーザーごとのフォルダにするか）、アクセスできるユーザー、読み取り専用か書き込みも許可するか、書き込み可能なユーザーの容量上限を設定します。書き込みを行うディスクのルートには、アップロード途中のファイルや専用のごみ箱を置く `.keptbox` フォルダが作成されます。これらのファイルは夜間のバックアップ対象外です。詳しくは [ADR 0044](adr/0044-disks-of-their-own.md) を参照してください。バックアップ先も同じ方法で選択できます。

メインディスクも一覧に表示されます。KeptBox を実行しているユーザーのホームフォルダ（`~`）で、隠しフォルダは除かれます。新しいフォルダもその場で作成できます。

KeptBox 自身のデータがあるディスクも、中にあるものごと丸ごと接続できます。データを含むフォルダーは除かれ、表示されず、その場所に何かを作ったり、名前を変えたり、削除したりすることはできません。バックアップ先には引き続きデータフォルダーを含めることはできず、どのディスクもその中に置くことはできません。

#### WebDAV サーバーやクラウドをディスクとして {#a-webdav-server-or-a-cloud-as-a-disk}

ディスクとはサーバー上のフォルダーです。WebDAV サーバー、別の KeptBox、または [rclone](https://rclone.org) が扱えるクラウドは、rclone がそこにマウントすればディスクになります。`rclone config` でリモートを追加したうえで、KeptBox を実行しているユーザーで一度だけ次を実行します。

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

次に *管理 → ストレージとバックアップ* で `/mnt/remote` を接続します。マウントが外れている間はフォルダーが空になるため、ディスクは未接続と表示され、その中のものが削除されたとは見なされません。相手側での変更は数秒以内ではなく 15 分以内に反映され、大きなフォルダーの一覧はサーバーのディスクより遅くなります。起動のたびにマウントするには、同じ `rclone mount` を `--daemon` なしで、KeptBox より先に起動する systemd サービスから実行してください。

#### ディスクと systemd サービス {#disks-and-the-systemd-service}

このサービスが書き込めるのは `/srv/kept` のみです。データ用、接続ディスク用、バックアップ用のいずれであっても、書き込みたい他のディスクは許可する必要があります。`sudo systemctl edit keptbox` を実行し、お使いのディスクのフォルダに合わせて以下の行を追加して再起動してください。

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### 設定からディスクを追加する {#disks-from-the-settings}

`KEPT_DISKS` を使うと、`/mnt/hdd/Photos` のような別の場所にあるフォルダを、1 つのアカウントのトップレベルフォルダとして表示できます。閲覧、プレビュー、ダウンロード、共有ができ、クォータの使用量には含まれません。**ここで設定したディスクは読み取り専用です。** KeptBox は中身を一切変更しないため、アップロード、名前変更、移動、削除は拒否されます。他のプログラムがそこで行った変更は数秒以内に反映されます。初回スキャンでは全ファイルを読み込んでハッシュを計算するため、大容量ディスクでは数時間かかることがありますが、その間もディスクは利用できます。ディスクがマウントされていない間もフォルダは一覧に表示されたままになり、再びマウントされるまでファイルを開けない状態になります。詳しくは [ADR 0014](adr/0014-attached-disks.md) を参照してください。

<!-- #endregion disks -->

### バックアップ {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` を設定すると、ユーザーに *設定 → ファイル → バックアップ* で使えるバックアップ先（別ディスク上のフォルダ、または [rclone](https://rclone.org) 経由のクラウド）を提供できます。ディスク上の場合は `<target>/<username>/files/` に通常のファイルとしてそのままコピーされ、削除・変更されたファイルは `.deleted/` に 30 日間保持されます。暗号化するかどうかは選択できます。クラウドの場合は常に暗号化されます。

クラウドを使う場合は、サーバーに rclone をインストールします（Docker イメージには含まれています）。
KeptBox の実行ユーザーとして `rclone config`（Docker の場合は `docker compose exec kept rclone config`）を一度実行してリモート（ここでは `mycloud` とします）を追加し、
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox` を設定してください。

暗号化されたバックアップは、新しいマシンであっても、保存先とパスフレーズさえあれば復元できます。

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

バックアップ先で一部のファイルが壊れたりなくなったりしても、ほかのファイルはすべて復元されます。復元できなかったファイルの名前は、同じフォルダの `Not brought back.txt` に記載されます。
こうした事態を防ぐため、KeptBox はバックアップのたびに保存先から一部のファイルを読み込んで確認し、壊れたりなくなったりしたファイルを再送します。
再送した場合は「バックアップ」画面にその旨が表示されます。

バックアップ先に保存できないファイルは除外され、「バックアップ」画面に名前が表示されます。たとえば、FAT32 のディスクでは 4 GB を超えるファイルを保存できません。
また、Windows 用にフォーマットしたディスク（exFAT、FAT32）にそのままコピーする場合、名前に `:` や `?` などが入ったファイルは保存できません。暗号化したバックアップなら、どんな名前でも保存できます。

ごみ箱、古いバージョン、共有リンクはバックアップに含まれません。詳しくは
[ADR 0019](adr/0019-encrypted-backup.md) を参照してください。

<!-- #endregion backup-targets -->

### 2 段階サインインが使えなくなった場合 {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

スマートフォンと回復コードの両方を失くした場合は、サーバー上で `kept reset-2fa <username>` を実行してください（`--data-dir` を指定するか、コンテナ内で実行します）。

<!-- #endregion lost-2fa -->

## 8. トラブルシューティング {#_8-troubleshooting}

<!-- #region troubleshooting -->

**「データ用ディスクが読み取り専用です」** NTFS の場合、Windows がディスクを使用中のまま終了していることがあります。高速スタートアップをオフにして Windows を完全にシャットダウンするか、`chkdsk` を実行してください。ext4 などの場合、Linux はディスクエラーを検出すると読み取り専用にします。`fsck` でディスクをチェックしてください。

**「データベースが破損しています」** 多くの場合、停電のあとに発生します。ファイル本体は通常のファイルなので影響はありません。メッセージに表示された `.kept/backups` 内の最新の日次コピーを `.kept/db.sqlite` に上書きコピーし、隣にある `-wal` と `-shm` ファイルを削除してください。日次コピーは 7 日分保持されます。復元すると、すべてがコピーを作成した日の状態に戻ります。その後にサインアウトさせたデバイスは再びサインインした状態になり、削除したリンクやアプリパスワード、変更前のパスワードもまた使えるようになります。復元後にこれらを確認してください。

**ディスクの空き容量が完全になくなった場合。** そのままでもサインインできます。KeptBox はそのために 80 MB をあらかじめ確保しており、ディスクがいっぱいになると解放する仕組みです。不要なファイルを削除してごみ箱を空にすれば、再び領域が確保されます。

- **「パスキーを使うには、サーバーをドメイン名と HTTPS で開く必要があります。」**: IP アドレスや通常の HTTP で開いています。[外部からアクセスする](#3-reaching-it-from-outside)のいずれかの方法を使ってください。
- **プロキシ背後でサインイン直後にサインアウトされる**: プロキシは HTTPS として扱っているのにブラウザーが HTTP を使っている（またはその逆）状態です。`KEPT_PUBLIC_URL` と、プロキシが `X-Forwarded-Proto` を送信しているか確認してください。
- **サーバーを入れ直したあと、Android アプリに「オフライン」と表示される**: 別のサーバーになったため、アプリは知らない自宅のアドレスには何も送信しません。*設定* からサインアウトして、もう一度サインインしてください。
- **nginx 背後でアップロードが 1 MB で止まる**: `client_max_body_size 0` が抜けています。
- **nginx 背後でライブ更新が届かない**: `proxy_buffering off` が抜けています。
- **ログに "cannot watch every folder" と表示される**: フォルダ数が非常に多く、Linux の監視上限に達しています。上限を引き上げてください（`sudo sysctl fs.inotify.max_user_watches=1048576`）。それまでは、KeptBox がその場所の変更を 15 分ごとに確認します。
- **ログに "withholding removals" と表示される**: 大量のファイルが一度に消えたため、ディスクがマウントされていない可能性を考慮して KeptBox が削除の反映を保留しています。実際に削除した場合は、ストレージが正常な状態で次回スキャンが行われたときに確定されます。詳しくは [ADR 0004](adr/0004-changes-outside-keptbox.md) を参照してください。
- **「サーバーのディスク上でこの操作の権限が KeptBox にありません」**: ファイルやフォルダの所有者がサーバー上の別のユーザーになっています。別のプログラム（多くの場合、root で動く音楽ダウンローダーなどのコンテナ）がそこにファイルを置いたときに起こります。所有者を KeptBox の実行ユーザーに変更してください（Docker では `KEPT_UID` を指定していない限り uid 1000 です）: `sudo chown -R 1000:1000 /path/to/the/folder`。再発しないように、そのコンテナも同じユーザーで実行させてください（compose ファイルで `user: "1000:1000"`、または `PUID` と `PGID` を指定します）。
- **ハードディスクがスリープ（スピンダウン）しない**: 誰も使っていない間、KeptBox は 1 日 1 回の全体確認以外はディスクにアクセスしません。`KEPT_SCAN_INTERVAL` に短い時間が設定されている場合は外してください。
  ディスクプール（Unraid の共有領域や mergerfs）は変更を通知しないため、誰かが KeptBox を使っている間だけ 15 分ごとに確認します。
  変更がすべてディスクプールか KeptBox を通じて行われるなら、`KEPT_SCAN_INTERVAL=24h` で十分です。
  ディスクがいつスリープするかはシステム側で設定します（例: `hdparm -S`）。バックアップや他のプログラムがディスクを起こしたままにしている場合もあります。
- **KeptBox を開くたびにハードディスクがスリープから復帰する**: データベースがそのディスクにあるためです。SSD がある場合は、データベースをそちらに移してください
  （`KEPT_FAST_DIR`、[使用するディスクの選び方](#which-disk)を参照）。
- **「サーバーのディスク容量が不足しています」**: データベースにいつでも書き込めるよう、空き容量が 512 MB 未満になるアップロードは拒否されます。
- ログは `docker compose logs -f` または `journalctl -u keptbox -f` で確認できます。

<!-- #endregion troubleshooting -->
