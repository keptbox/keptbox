---
description: 1 つの compose ファイルで KeptBox を CasaOS、ZimaOS、Portainer、Dockge などのホームサーバーシステムにインストールします。
---

# ホームサーバーシステム上で

CasaOS、ZimaOS などのシステムでは、サーバーにアプリのページが表示されます。これらは Docker アプリを実行するので、KeptBox も実行できます。

## CasaOS と ZimaOS {#casaos-and-zimaos}

1. **App Store** を開き、**Custom Install** を選択して、インポート用のボタンを押します。
2. **Docker Compose** の下にこのファイルを貼り付けて確認します:

<<< ../../../deploy/casaos/docker-compose.yml

3. インストールして、スタートページから KeptBox を開きます。

ファイルは `/DATA/AppData/keptbox/data/files/<username>/` にあります。別のディスクに保存するには、インストール前にボリュームの `:` より前の部分を変更します。たとえば `/DATA/AppData/keptbox/data` を `/mnt/hdd/keptbox` にします。

::: tip ストアについて
KeptBox はまだ各社のアプリストアにはありません。最初のリリース後に各ストアで提供される予定です。
:::

## Portainer、Dockge など {#portainer-dockge-and-others}

Docker Compose ファイルを読み込めるシステムなら、KeptBox を実行できます。新しいスタックを作成し、これを貼り付けます:

<<< ../../../deploy/compose.yml

その場合、`./data` フォルダーはスタックのファイルの隣にあります。ファイルを別の場所に置きたい場合は、その代わりにフルパスを記入してください。

次へ: [最初のステップ](/start/first-steps)。
