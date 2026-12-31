<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox ロゴ">

# KeptBox

### あなたのファイルを、自宅で。

ファイル、写真、音楽、スマートフォンのバックアップのための、あなた専用のプライベートクラウド。<br>
自分のコンピューターで動く小さなサーバーひとつ。Web、Android、Windows、macOS、Linux 向けのアプリ付き。<br>
無料・オープンソース。

[![最新リリース](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![ライセンス: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![サーバー: Go](https://img.shields.io/badge/server-Go-00add8)
![アプリ: Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![スポンサー](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptboxを支援する)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
**日本語** · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*これは翻訳版です。英語版 README が原本です。*

**[ドキュメント](https://keptbox.github.io/keptbox/ja/)** ·
[はじめに](#1分で始める) ·
[機能](#主な機能) ·
[アプリ](#アプリ) ·
[セキュリティ](#検証できるセキュリティ) ·
[ロードマップ](#今後の予定) ·
[支援](#keptboxを支援する)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Web アプリ上のファイルとフォルダー">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>待機時のメモリ使用量</td>
    <td align="center"><b>1つのプログラム</b><br>データベース設定不要</td>
    <td align="center"><b>10言語</b><br>あなたの言語も歓迎</td>
    <td align="center"><b>3,800+件のテスト</b><br>すべての変更前に実行</td>
    <td align="center"><b>0</b><br>広告・トラッカー・有料プラン</td>
  </tr>
</table>

## KeptBoxを選ぶ理由

- 📱 **スマートフォンを自動バックアップ。** カメラ、WhatsApp、その他お好みのフォルダーをバックグラウンドで自分のディスクへ保存します。
- 🖼️ **どんな写真もすぐに見つかる。** タイムライン、写っている人物、地図、アルバム、思い出、そして写真に書かれた文字での検索に対応しています。
- 💻 **パソコンでも。** Windows、macOS、Linux 向けのプログラムが、両側でフォルダーを同じ状態に保つか、バックアップだけを行います。
- 🗂️ **ファイルはそのまま普通のファイルとして保存。** ディスク上の通常のフォルダーに置かれ、どのプログラムからも開けます。KeptBox の利用をやめても、ファイルはすべてそのまま残ります。
- 🪶 **古いコンピューターでも軽快に動作。** 待機時のメモリ使用量は約 60 MB。Raspberry Pi 4 やメモリ 1 GB のサーバーで十分です。
- ⏪ **誤って削除しても元に戻せます。** ゴミ箱、過去のバージョン、そしてフォルダー全体を過去の日時の状態に復元できる Rewind を備えています。
- 🔒 **本物のプライバシー。** パスキー、二段階認証、そしてサーバー側ですら内容を読めない暗号化保管庫（Vault）を搭載しています。
- 👨‍👩‍👧 **家族みんなのための設計。** 一人ひとりのアカウントと容量上限、共有フォルダーやアルバム、パスワードと有効期限を設定できる共有リンクに対応しています。
- 🚚 **引っ越しも簡単。** Nextcloud、ownCloud、Immich、Dropbox、Google Takeout、または NAS からすべて移行できます。

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="KeptBox Web アプリの写真ページ：家族の写真を日付順のタイムラインで表示"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="地図上に表示された写真"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="マイファイル"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="パスワードと有効期限を設定した共有リンク"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind：過去の時点のままのファイル"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="サーバーからは読めない暗号化保管庫（Vault）"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Android アプリのホーム画面：空き容量、最新の写真とファイル">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="スマートフォン上のマイファイル">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="アプリのバックアップページ">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Android アプリの写真一覧">
</p>

<p align="center"><sub>架空の家族のライブラリーです。写真は Unsplash のものです（<a href="#謝辞">謝辞</a>を参照）。</sub></p>

## 1分で始める

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

`http://<your server>:8080` を開いてアカウントを作成します。手順はこれだけです。ファイルは `./data/files/<username>/` に保存されます。

Docker を使わない場合や、自宅の外からアクセスしたい場合は、**[ドキュメント](https://keptbox.github.io/keptbox/ja/)** でそれぞれの方法を順を追って解説しています。

## 主な機能

| | |
|---|---|
| **写真と動画** | 日・月・年ごとのタイムライン、写っている人物、地図、アルバム、過去の同じ日の思い出、モーションフォト、スライドショー、回転と切り抜き。写真に書かれた文字も検索で見つかります。顔と文字は、オンにするとお使いのサーバー上で読み取られます（より多くのメモリが必要です）。 |
| **クリーンアップ** | ほぼ同じ写真、ぼやけた写真、スクリーンショット、完全に同じファイル、最も大きいものと最も古いもの。消すものはあなたが選びます。 |
| **スマートフォンのバックアップ** | 新しい写真、動画、その他のフォルダーをバックグラウンドで送信。一度送ったものは再送せず、途中で切れても再開します。Wi-Fi のみ、モバイルデータの上限、アルバム別・日付別のフォルダー分けに対応。サーバーのコピーと比較してから、スマートフォンの空き容量を増やせます。 |
| **ファイル** | 中断しても再開できるサイズ制限なしのアップロード、ファイル名とドキュメント内の検索、お気に入り。PDF、Word、Excel、PowerPoint、動画、音楽、Markdown、アーカイブ、3D モデルをブラウザーでそのまま開けます。 |
| **パソコン** | Windows、macOS、Linux でフォルダーを同じ状態に保つか、バックアップだけを行います。ファイルには状態アイコンが表示されます。Linux ではファイルのオンデマンド表示も使えます。ほかのプログラムからは WebDAV も使えます。 |
| **音楽** | 曲をアルバム別、アーティスト別、フォルダー別に、ジャケット付きで表示。キュー、スリープタイマー、スマートフォンにオフライン保存できる機能もあります。 |
| **共有** | パスワード、有効期限、上限を付けられるリンク、相手がアップロードできるリンク、そしてサーバーのユーザーと共有するフォルダーやアルバム。 |
| **プライベート** | 暗号化された金庫、ロックされたフォルダ、パスキー、2 段階サインイン、プログラムごとのアプリパスワード。 |
| **元に戻す** | ごみ箱、過去のバージョン、フォルダー全体を戻せる巻き戻し。 |
| **運用** | ひとりずつのアカウントと容量の上限、複数のディスク（すでにファイルが入っているものも可）、別のディスクへまたは暗号化してクラウドへ行う毎晩のバックアップ、署名付きアップデート。SQLite 内蔵、お好みで PostgreSQL も使えます。 |

それぞれの詳しいページへのリンク付き一覧：**[できることのすべて](https://keptbox.github.io/keptbox/start/features)**。

## アプリ

最新バージョンは **0.10.10**（[新着情報](../releases/0.10.10.md)）。

| | |
|---|---|
| **Web** | あらゆるブラウザーですべての機能を利用可能。サーバーに同梱されています。 |
| **Android** | APK は [Releases](https://github.com/keptbox/keptbox/releases/latest) ページにあり、Obtainium で常に最新に保てます。F-Droid と Google Play にも対応予定です。 |
| **Linux** | ファイルのオンデマンド表示とともに、コンピューター上のフォルダーをサーバーと同じ状態に保つ（またはバックアップのみ行う）ことができます。AppImage、.deb、.rpm、Arch 版は [Releases](https://github.com/keptbox/keptbox/releases/latest) ページにあります。[インストール方法](https://keptbox.github.io/keptbox/ja/use/computer) |
| **Windows** | Windows 10 以降向けの同期・バックアッププログラム。ファイルに状態アイコンが表示されます：[KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe)。 |
| **macOS** | macOS 13 以降（Apple・Intel）向けの同期・バックアッププログラム：[KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg)。 |
| **iPhone、iPad** | ブラウザーで使う Web アプリ。専用アプリは開発中です。 |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="GitHub で入手" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Obtainium で入手" height="40"></a>
</p>

## 検証できるセキュリティ

- **3,800 件を超える自動テスト**が、サーバー、Web アプリ、Android アプリを対象に、すべての変更のマージ前に実行されます。
- **テスト自体もテストしています。** ファイル、アカウント、共有を守るコードを意図的に壊し、テストがそれを検出できるか確認しています。
- **自ら攻撃テストを実施しています。** サインイン、共有リンク、アップロード、暗号化保管庫（Vault）には侵入を試みるテストが組み込まれており、発見された問題と修正内容は[レビュー記録](../../docs/reviews/)に公開しています。
- **アップデートは署名付きで、** まずデータベースのコピーを作成し、新しいバージョンのデータベースには一切手を加えません。
- **隠し事はありません。** [脅威モデル](../../docs/threat-model.md)、[他社インシデントからの教訓](../../docs/security-lessons.md)、そして[すべての設計判断の理由](../../docs/adr/)をこのリポジトリで公開しています。

どのストレージでもそうであるように、コピーをもう 1 つ保管してください。保存先を指定すれば、KeptBox が毎晩バックアップを作成します。脆弱性を見つけた場合は [SECURITY.md](../../SECURITY.md) をご覧ください。

## 翻訳や改善にご協力ください

KeptBox は英語、トルコ語、アラビア語、中国語、フランス語、ドイツ語、日本語、ポルトガル語、ロシア語、スペイン語に対応しています。このうち 8 言語は機械翻訳によるものなので、ネイティブスピーカーならより自然な表現にすぐ気づくはずです。**プログラミングの知識は不要です。**
[表現を修正したり新しい言語を追加したりする方法はこちら](https://keptbox.github.io/keptbox/ja/about/translating)をご覧ください。

うまく動かない点や足りない機能がありますか？[不具合を報告する](https://github.com/keptbox/keptbox/issues/new?template=problem.yml)か、
[アイデアを提案する](https://github.com/keptbox/keptbox/issues/new?template=idea.yml)からぜひお知らせください。すべての報告に目を通しています。

## 今後の予定

Windows 向けファイルのオンデマンド表示 · iOS アプリ · F-Droid および Google Play · 外部セキュリティ監査 ·
プレーンファイルとして保存するメモ機能。優先順位とご意見の送り方は[ロードマップ](https://keptbox.github.io/keptbox/ja/about/roadmap)をご覧ください。

## 開発体制

シニアソフトウェアエンジニアが 1 名、KeptBox の方向性や使い心地を決め、実際の自宅サーバーやスマートフォンで毎日運用しています。すべての変更は同じテストとレビューを経ており、そのすべてをここで閲覧・実行できます。

自分でビルドしてみたい場合は、Go 1.27+、Node.js 24+、pnpm があれば `make build` で `./bin/kept` を生成できます。変更を加える際は [CONTRIBUTING.md](../../CONTRIBUTING.md) をご覧ください。

## KeptBoxを支援する

KeptBox は無料であり、今後もずっと無料です。有料プランも、広告も、投資家もありません。もしお役に立っているなら、開発の継続を支援していただけます：

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Buy me a coffee で支援する" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="暗号資産" height="36"></a>
</p>

このリポジトリの [docs/funding.md](../../docs/funding.md) に記載されている支払い方法のみを信頼してください。

## ライセンス

- コード：[GNU AGPL v3](../../LICENSE)。自由に使用、改変、ホストできます。配布する場合やネットワークサービスとして提供する場合は、同じライセンスのもとで変更内容を公開してください。
- KeptBox の名称およびロゴは商標であり、コードのライセンスの対象外です：[TRADEMARK.md](../../TRADEMARK.md)。
- コントリビューションは [Contributor License Agreement](../../CLA.md) のもとで受け付けています。

## 謝辞

スクリーンショットおよびプロモーション動画内の写真は [Unsplash](https://unsplash.com) の写真家の方々によるもので、[Lorem Picsum](https://picsum.photos) を通じて配信されています。各写真の撮影者は [promo/dataset/photos.py](../../promo/dataset/photos.py) が出力する `credits.txt` に記載されています。
動画の制作方法については [promo/README.md](../../promo/README.md) をご覧ください。
写真家の皆さま、そして KeptBox の基盤となっているオープンソースプロジェクト（Go、SQLite、PostgreSQL、Svelte、Flutter、および `go.mod`、`package.json`、`pubspec.yaml` に記載されたライブラリー）に感謝します。
