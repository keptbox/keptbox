# すべてのコマンド

KeptBox は `kept` という 1 つのプログラムで動きます。普段使うのはサーバーを起動する `serve` くらいで、残りはメンテナンス用のコマンドです。

::: tip コマンドの実行場所
**Docker** の場合は、`compose.yml` のあるフォルダで実行します。**systemd** の場合は、`kept` ユーザーとして実行し、`--data-dir` でデータフォルダを指定します。どのコマンドも `kept move -h` のように `-h` を付けると使い方を確認できます。
:::

| コマンド | 内容 | サーバーの状態 |
|---|---|---|
| [`kept serve`](#start-the-server) | サーバーを起動する | |
| [`kept backup`](#copy-the-database) | データベースをコピーする | 起動中でも可 |
| [`kept restore`](#bring-back-an-encrypted-backup) | 暗号化バックアップからファイルを復元する | 不要 |
| [`kept move`](#move-the-data-to-another-disk) | データを別のディスクへ移動する | 停止中 |
| [`kept database copy`](#change-the-database) | SQLite と PostgreSQL の間でコピーする | 停止中 |
| [`kept update`](#update-and-go-back) | 新しいバージョンを入れる、または元に戻す | 起動中でも可（戻すときは停止中） |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | ユーザーの 2 段階サインインをオフにする | 起動中でも可 |
| [`kept version`](#which-version) | バージョンを表示する | 起動中でも可 |

## サーバーを起動する {#start-the-server}

通常はサービスやコンテナが自動で行います。試しに手動で起動するには、次のようにします。

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

フラグはすべて[設定](/run/settings)としても指定できます。

## データベースをコピーする {#copy-the-database}

サーバーが動いたまま安全に実行できます。実行すると、コピー先のパスが表示されます。

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

コピーされるのはデータベースのみで、ファイル自体は含まれません。詳しくは[バックアップ](/run/backups)をご覧ください。

## 暗号化バックアップを復元する {#bring-back-an-encrypted-backup}

必要なのはバックアップとパスフレーズだけです。KeptBox を一度も入れたことのないマシンでも復元できます。復元先のフォルダは空にしておいてください。

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## データを別のディスクへ移動する {#move-the-data-to-another-disk}

空き容量を確認してからコピーし、1 バイトずつ照合したうえで切り替えます。元のデータは削除するまでそのまま残ります。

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

問題なく動くことを確認できたら、古いコピーを削除します。

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

ディスクが別のパスで認識された場合は、フォルダの代わりに `--found /new/path/keptbox` と指定して現在の場所を伝えます。詳しくは[ディスクの選択](/start/disk)をご覧ください。

## データベースを変更する {#change-the-database}

簡単なのは Web アプリの *管理 → サーバー → データベース* から行う方法です。手動で行う場合は、サーバーを止めてから次のように実行します。

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

コピー元のデータベースは変更されません。元に戻す方法も含め、詳しくは [PostgreSQL](/run/database) をご覧ください。

## アップデートと元に戻す方法 {#update-and-go-back}

Docker ではイメージを更新します。

```sh
docker compose pull && docker compose up -d
```

Docker を使わない場合:

```sh
sudo kept update --check    # 新しいリリースがあるか確認するだけ
sudo kept update
sudo systemctl restart keptbox
```

前のバージョンに戻すには、[アップデートと元に戻す方法](/run/updates)をご覧ください。

## サインインできないユーザーを助ける {#help-someone-who-cannot-sign-in}

スマートフォンと回復コードの両方を失くしてしまったユーザー向けです。

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## バージョンを確認する {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## ログを見る {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
