---
description: "Windows、macOS、Linux パソコンのフォルダーを KeptBox サーバー上のフォルダーと同じ状態に保ちます：デスクトッププログラムをインストールし、フォルダーを選び、必要なときだけファイルをダウンロードできます。"
---

# パソコンで使う

デスクトップ用プログラムは、パソコンのフォルダーをサーバーと同じ状態に保つか、バックアップだけを行います。Intel または AMD プロセッサーの Windows と Linux の PC、および Mac 向けです。Web アプリもあるほか、ファイルを[ネットワークドライブ](/use/webdav)としても利用できます。

<Shot name="computer" alt="ファイルを同じ状態に保っているデスクトッププログラム" />

## Windows にインストール {#install-it-on-windows}

Windows 10 以降向けです。

1. [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) をダウンロードして開きます。
2. Windows はまだこのインストーラーを認識せず、「Windows が PC を保護しました」と表示します。**詳細情報** をクリックしてから **実行** をクリックします。
3. KeptBox はあなたのアカウントにインストールされて開きます。管理者権限は必要ありません。

## Mac にインストール {#install-it-on-a-mac}

macOS 13 以降、Apple プロセッサーまたは Intel プロセッサーの Mac 向けです。

1. [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg) をダウンロードして開き、**KeptBox** を **Applications** にドラッグします。
2. アプリケーションから KeptBox を開きます。macOS はまだこれを認識せず、開けなかったと表示します。*ゴミ箱に移動* ではなく **完了** をクリックします。
3. **システム設定 → プライバシーとセキュリティ** を開き、*「KeptBox」はブロックされました* までスクロールして **このまま開く** をクリックします。macOSは、新しいバージョンをダウンロードするたびにこの確認をもう一度求めることがあります。

## Linux にインストール {#install-it}

| システム | ファイル | 方法 |
|---|---|---|
| すべての Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | 実行可能にして開く |
| Debian 12、Ubuntu 22.04、Mint 21 以降 | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora、RHEL 9 以降 | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch、Manjaro、EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

<strong>AppImage</strong> は、インストールせずに実行できる単一のファイルです。長期間置いておける場所、たとえばホームフォルダー内の <em>Applications</em> フォルダーに置いてください。右クリックしてプロパティを開き、プログラムとして実行できるようにします（または `chmod +x KeptBox-x86_64.AppImage`）。あとはダブルクリックするだけです。メニューにも自動で追加されます。FUSE が不足していると表示されますか？`fuse3` をインストールするか、`--appimage-extract-and-run` を付けて起動してください。

### システムの更新と一緒に届く新しいバージョン {#repository}

KeptBox のパッケージリポジトリを一度追加すれば、コンピューター用プログラムの新しいバージョンはシステムの他の更新と一緒に届きます。署名されているため、私たちのものではないパッケージはシステムが拒否します。
KeptBox がすでにインストールされているかどうかは関係ありません。

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` と `zypper` は、KeptBox のパッケージの鍵を信頼するかどうかを一度だけ尋ねます。

## 開始 {#start}

1. KeptBox を開き、サーバーのアドレスと自分のアカウントでサインインします。
2. 同期する内容を選びます。すべてのファイルか、一部のフォルダーです。
3. ウィンドウを閉じます。KeptBox は時計の横のトレイで動き続けます（Mac ではメニューバー）。これからはパソコンの起動時に自動で始まります。設定でこれをオフにできます。

**サーバーのディスクが複数ありますか？** フォルダの保存先は **サーバー上のディスク** から選びます。ディスクが接続されていない間、そのフォルダは待機し、どちら側のファイルも削除されません。

パソコンで変更した内容は約2秒後にサーバーに反映され、その逆も同じです。

### 双方向にするか、バックアップだけにするか {#backup-only}

フォルダーを追加するときにそれぞれ選択し、あとから <strong>Folders</strong> で変更できます。

| 起きること | Keep both the same | Back up only |
| --- | --- | --- |
| パソコンでファイルが新規作成または変更されたとき | サーバーに送られます | サーバーに送られ、古いものは[バージョン](/use/undo#old-versions)に残ります |
| パソコンでファイルが削除されたとき | サーバーのゴミ箱に入ります | サーバーに残ります |
| サーバーでファイルが新規作成または変更されたとき | パソコンに届きます | 届きません |
| サーバーでファイルが削除されたとき | パソコンからも削除されます | パソコンに残り、変更したときだけもう一度送られます |

3 つ目の方法、<strong>Back up into the vault</strong> は[下](#into-the-vault)にあります。

設定を変えても何も削除されません。<strong>Keep both the same</strong> に戻すと、サーバーにだけあるものもパソコンに届きます。

### 一部のフォルダーやファイルだけ {#only-some}

<strong>Folders</strong> ではサブフォルダーを除外できます。除外したサブフォルダーはサーバーに残り、ここでは容量を使いません。

<strong>Files to sync</strong>（または <strong>Files to back up</strong>）で、フォルダーごとに送るファイルを選べます。

- <strong>Only what I choose</strong>: 写真、動画、音楽、ドキュメントだけ、または `mp3, flac` のような拡張子で指定したファイル。
- <strong>All but what I choose</strong>: `iso, zip` など、指定したもの以外のすべて。
- <strong>Hidden files</strong>: オフにすると、`.env` や `.git` のようなファイルはそのまま残ります。

これによりファイルが削除されることはありません。同期されなくなったファイルはパソコンとサーバーの両方に残り、変更内容が一方からもう一方へ反映されなくなります。

<strong>Files on demand</strong>（Linux）はすべてのファイルを表示し、開いたファイルだけをダウンロードします。`fuse3` が必要です。フォルダーを追加するときに有効にするか、後から <strong>フォルダ</strong> で有効にできます。

### 金庫へ {#into-the-vault}

フォルダは、サーバーでさえ中身を読めない[金庫](/use/vault)へバックアップできます。フォルダを追加するときに <strong>Back up into the vault</strong> を選び、金庫のパスワードを一度入力してください。あとは、金庫がロックされている間も自動でバックアップされます。

- 各ファイルは送る前にパソコン上で暗号化されます。パソコンはパスワードも金庫を開く鍵も保存せず、金庫の中身を読むこともできません。
- <strong>パソコン上のファイルはそのまま残ります</strong>。パソコンを使う人なら誰でも読めます。紛失や盗難の可能性がある場合は、パソコンのディスクも暗号化してください。
- パソコンで削除したり名前を変えたりしたものも、金庫に残ります。ファイルが変更されると、金庫には新しい方のファイルが残ります。
- 金庫で削除したものは、自動では戻ってきません。あるフォルダのファイルを金庫ですべて削除すると、すべてがもう一度送られます。
- パソコンを失くしましたか？ブラウザーかアプリで金庫を開き、<strong>デバイス</strong>の一覧からそのパソコンを外してください。

すでに同期またはバックアップしているフォルダは、この方法では金庫へ移動されません。先に同期を止め、<strong>Back up into the vault</strong> で追加し直してから、暗号化されていないコピーをサーバーとそのごみ箱から削除してください。

## デスクトップ、ドキュメント、ピクチャ {#own-folders}

最初のページと **フォルダ** の下にある **このパソコンをバックアップ** を使うと、この 3 つをまとめてサーバーに保存できます。元のフォルダーはそのまま残ります。サーバー上では、パソコンの名前が付いたフォルダーに入ります。バックアップだけが行われるため、パソコンで削除したものもサーバーに残ります。そうしたくない場合は <strong>Keep both the same</strong> を選んでください。**マイファイル** 全体をこのパソコンにも同期していますか？その場合、そのフォルダはパソコン側では除かれ、同じものがパソコンに二重に置かれることはありません。OneDrive が管理しているフォルダーと、Mac の写真・ミュージック・TV のライブラリは除外されます。

## バッテリー駆動時 {#on-battery}

**設定 → バッテリー駆動時は一時停止**: 充電器をつなぎ直すまで、送信も受信も止まります。**再開** を押すとすぐに続きます。

## ファイルマネージャーで {#in-your-file-manager}

**Windows と Mac では**、設定に 2 つのスイッチがあります：

- **ファイルの状態アイコン**：緑のチェックはサーバー上、青い矢印はそこへ送信中、赤は保存できないことを示します。Mac では macOS が一度だけシステム設定で確認します。右クリックメニューにも KeptBox のメニューがあります。Windows では管理者が一度だけ許可します。アイコンが表示されない場合はサインアウトしてサインインし直してください。
- **ディスクのように表示**：KeptBox のフォルダをエクスプローラーの左側と「PC」に、Mac では Finder のサイドバーに表示します。

<strong>Dolphin では</strong>、KDE のファイルマネージャー上で各ファイルがサーバーにあるかどうかが表示され、右クリックメニューに KeptBox のメニューが表示されます。<strong>Settings → Show in Dolphin</strong> で有効にします。KDE Plasma 6 が必要です。

## 共有メニューで {#in-the-share-menu}

KeptBox のどのフォルダーにも入っていないファイルは、今の場所からそのままアップロードできます。ファイルを選んで共有メニューを開き、KeptBox を選びます。小さなウィンドウにファイルが表示され、サーバー上のどのフォルダーに入れるかを尋ねられます（前回のフォルダーを記憶しています）。サーバー上のファイルが上書きされることはなく、同じ名前がある場合は番号が付きます。

- **Linux、KDE**: 右クリックして **共有 → KeptBox にアップロード**。先に **設定 → Dolphin に表示** をオンにし、一度ログアウトしてログインし直してください。Thunar では **送る**、Nemo では右クリックメニュー、GNOME の「ファイル」では **スクリプト** の下にあります。
- **Mac**: 右クリックして **共有 → KeptBox**。先に **設定 → 共有メニューに KeptBox** をオンにしてください。
- **Windows**: 右クリックして **送る → KeptBox**。Windows 11 では **その他のオプションを表示** の下にあります。

## 新しいバージョン {#new-versions}

KeptBox は 1 日 1 回 GitHub で新しいバージョンを確認し、ウィンドウに表示します。設定でこの機能をオフにするか、**Look now** をクリックできます。何も自動ではインストールされません：

- AppImage は、署名が確認された後に <strong>Install</strong> をクリックすると置き換えられます。その後、<strong>Start again</strong> をクリックします。AppImageUpdate などのプログラムでも更新でき、変更された部分だけをダウンロードします。
- [リポジトリ](#repository)を追加している場合、Linux 用パッケージはシステムの更新と一緒に届きます。
- Windows の場合、Mac の場合、またリポジトリのないパッケージの場合も、<strong>ダウンロード</strong> をクリックするとリリースのページが開きます。最初と同じように新しいものをインストールしてください。

## 削除 {#remove-it}

Windows の場合：**設定 → アプリ → インストール済みのアプリ → KeptBox → アンインストール**。

Mac の場合：設定で **起動時に開始** と **ディスクのように表示** をオフにし、メニューバーから KeptBox を終了して、アプリケーションからゴミ箱へ移動します。

Linux の場合：`sudo apt remove keptbox-desktop`、`sudo dnf remove keptbox-desktop`、`sudo zypper remove keptbox-desktop`、または `sudo pacman -R keptbox-desktop`。AppImage を削除します。同期したフォルダーは、パソコン上でもサーバー上でもそのまま残ります。設定は `~/.config/KeptBox`、Windows では `%AppData%\KeptBox`、Mac では `~/Library/Application Support/KeptBox` にあります。
