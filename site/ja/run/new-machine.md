# 別のマシンへの移行

ファイル、アカウント、共有、バージョン、設定など、KeptBox のデータはすべてデータフォルダに入っています。そのフォルダを丸ごと移せば、新しいマシンでも元の環境がそのまま再現されます。

::: tip 別のディスクに移すだけなら
同じマシンの中であれば、`kept move` で 1 バイトずつ照合しながら安全に移せます。詳しくは[ディスクの選択](/start/disk)をご覧ください。
:::

## 1. 古いサーバーを止める {#_1-stop-the-old-server}

動いているサーバーのフォルダは絶対にコピーしないでください。データベースが書き込み途中の状態でコピーされてしまうおそれがあります。

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. データフォルダをコピーする {#_2-copy-the-data-folder}

場所は Docker なら `./data`、systemd サービスなら `/srv/kept` です。その中に `location` というファイルがある場合は、データが別のディスクへ移動されています。移動先の場所はそのファイルに書かれているので、そちらのフォルダをコピーしてください。

新しいマシンで、アドレス部分を自分の環境に合わせて書き換えて実行します。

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

両方のフォルダの末尾にある `/` を忘れないようにしてください。systemd の場合は、あらかじめ新しいマシンに [KeptBox をインストール](/start/linux)してから停止しておきます。また、古いマシンにサインインするアカウントに、そのフォルダの読み取り権限が必要です。

## 3. 新しいサーバーを起動する {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

KeptBox は同じバージョンか、それより新しいものを使ってください。これまでと同じパスワードでサインインできます。

## 4. 接続先を切り替える {#_4-point-everything-to-it}

- アドレスが変わった場合は、`KEPT_PUBLIC_URL` を[新しいアドレス](/start/outside)に設定し、アプリの *設定* の上部でもアドレスを変更してください。
  新しいアドレスでサインインし直すこともできます。同じアカウントなら、スマートフォンにあるファイルはそのまま残り、すべてを送り直すこともありません。
- パスキーはホスト名に結び付いています。ホスト名が変わった場合は、パスワードでサインインしてパスキーを登録し直してください。
- 以前に共有したリンクは、アドレスが変わらない場合にのみそのまま使えます。

新しいマシンでファイルや写真をいくつか開いて確認できるまで、古いフォルダは残しておきましょう。

::: warning 両方を同時に使わないでください
古いサーバーと新しいサーバーを同時に使い続けないでください。互いに同期されないため、片方に追加したファイルはもう片方に反映されません。
:::
