<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBoxのロゴ">

# KeptBox

### あなたのファイルを、自宅に。

ファイルや写真のための、高速でプライベートなセルフホスト環境:<br>
WebアプリとAndroidアプリ、そして自分の手元で動かせる小さなサーバーがひとつに。

[![最新リリース](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![ライセンス: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![サーバー: Go](https://img.shields.io/badge/server-Go-00add8)
![アプリ: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![スポンサー](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptboxを支援する)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
**日本語** · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*これは翻訳版です。英語版 README がリファレンスとなります。*

**[ドキュメント](https://keptbox.github.io/keptbox/ja/)** ·
[はじめに](#1分で始める) ·
[主な機能](#主な機能) ·
[アプリ](#アプリ) ·
[セキュリティ](#検証できるセキュリティ) ·
[ロードマップ](#今後の予定) ·
[支援](#keptboxを支援する)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Webアプリ上のファイルとフォルダ一覧">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="ブラウザで開いたWord文書"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="ファイル名やドキュメント内のテキスト検索"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="パスワードと有効期限付きの共有リンク"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="サーバーにも読めない金庫"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: ファイルを以前の状態に"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="KeptBox Webアプリの写真ページ：家族の写真が日付ごとのタイムラインで表示されている画面"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="地図上に表示された写真"></td>
    <td><img src="../../docs/assets/music.jpg" alt="ブラウザ上での音楽再生"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="ユーザー、ディスク、バックアップ"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Androidアプリのホーム画面：空き容量、最新の写真とファイル">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="スマートフォンのマイファイル">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="アプリの「バックアップ」ページ">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Androidアプリの写真画面">
</p>

<p align="center"><sub>架空の家族のライブラリです。写真はUnsplashのものを使用しています（<a href="#謝辞">謝辞</a>を参照）。</sub></p>

---

KeptBoxは、ファイルと写真を自宅で保管するためのソフトウェアです。ファイルは自分のディスクに保存し、スマートフォンの写真を自動バックアップし、家族と共有できます。間に第三者が入ることはありません。広告なし、テレメトリなし、開発元へのアカウント登録も不要です。

テレビの下に置くような小さなマシン向けに作られています。**プログラムは1つだけで、データベースサーバーもRedisもcronも不要**です。Raspberry Pi 4や1 GBのVPSで十分に動作します。

## KeptBoxを選ぶ理由

| | |
|---|---|
| 🗂️ **ファイルは普通のファイルのまま** | すべてのファイルはディスク上に通常のファイルとして保存されます。KeptBoxの使用をやめても、フォルダはそのまま残ります。ファイルマネージャーやrsync、SMBでファイルをコピーすれば、数秒以内に反映されます。 |
| ⚡ **小さなプログラム1つだけ** | Webアプリを内蔵した単一のGoバイナリです。他にインストールしたり、更新したり、常駐させたりする必要はありません。 |
| 🛡️ **データを壊さないアップグレード** | 新バージョンは変更前にデータベースをコピーし、どの旧バージョンからもアップグレードできます。また、より新しいバージョンのデータベースには手をつけません。過去の実際のビルドが残したデータフォルダを使ってテストされています。 |
| 🗑️ **知らないうちに消えることはない** | 削除したファイルはすべてゴミ箱に入り、古いバージョンも保持され、フォルダは任意の日付の状態に戻せます。未マウントのディスクを「すべて削除された」と誤認することもありません。 |
| 🔄 **確実な同期** | サーバー側で安定したファイルID、リビジョン、変更ジャーナルを管理しています。リネームにも追従し、競合時は両方のファイルを残し、中断したアップロードも途中から再開できます。 |
| 🔒 **設計段階からのプライバシー保護** | パスキー、2段階認証、サーバー側からも読めない暗号化保管庫（Vault）、パスワードと有効期限付きの共有リンクを備えています。 |

## 主な機能

**ファイル**: フォルダ管理、サイズ制限なしの再開可能なアップロード、ゴミ箱、バージョン履歴、特定の日付への復元、お気に入り、ファイル名およびドキュメント内のテキスト検索。画像、動画、音声、PDF、テキスト、アーカイブ、さらにWord・Excel・PowerPointファイルもブラウザ上でそのままプレビューできます。

**写真**: 日付ごとのタイムライン、地図表示、他の人との共有アルバム。写真に写っている人物の検出とグループ化も、自分のサーバー上で完結します。

**スマートフォンのバックアップ**: カメラや任意のフォルダ（WhatsAppを含む）をバックグラウンドでバックアップ。端末上のアルバム構造もアルバムとしてそのまま保持されます。

**共有**: パスワードと有効期限を設定できる共有リンク、他のアカウントとのフォルダ共有、アルバム共有。

**家族の管理者向け機能**: 容量制限付きアカウント、複数ディスク対応（共有、または1人1台）、別ディスクへの暗号化バックアップ、SQLiteまたはPostgreSQL（KeptBox自身がセットアップ・起動可能）、各種ファイルマネージャーやrclone向けのWebDAV、Google Takeout・Dropbox・Immich・他のWebDAVサーバーからのインポート。

**対応言語**: 英語とトルコ語に加え、アラビア語、中国語、フランス語、ドイツ語、日本語、ポルトガル語、ロシア語、スペイン語（機械翻訳）。[誤訳を直すのにご協力ください](https://keptbox.github.io/keptbox/ja/about/translating)、またはあなたの言語を追加してください。

## 1分で始める

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

`http://<your server>:8080` を開いて管理者アカウントを作成してください。ファイルは `./data/files/<username>/` に保存されます。

自宅の外からHTTPSでアクセスするには、Tailscale（最も簡単）、Cloudflare Tunnel、Caddy、またはnginxを利用でき、それぞれ検証済みの設定を用意しています。[**ドキュメント**](https://keptbox.github.io/keptbox/ja/)では、これらの設定方法、すべての機能、バックアップ、アップデート、トラブルシューティングについて解説しています。[インストールガイド](../../docs/install.md)も1ページにまとめてここにあります。

## アプリ

| | |
|---|---|
| **Web** | すべての機能をあらゆるブラウザで利用可能。サーバーに同梱されています。 |
| **Android** | ファイル、写真、バックアップ、オフラインファイル、保管庫（Vault）、共有に対応。APKは[リリース](https://github.com/keptbox/keptbox/releases/latest)ページにあり、Obtainiumで自動更新できます。Google PlayとF-Droidにも対応予定です。 |
| **デスクトップ** *(近日公開)* | PCとサーバー間でフォルダを双方向に同期します。現在Linuxプレビュー版をテスト中で、Dolphin上で各ファイルの保持状態を確認できます。WindowsとmacOSも順次対応予定です。詳しくは[今後の予定](#今後の予定)をご覧ください。 |
| **iOS** | 開発中。 |
| **その他** | WebDAV対応: Windows Explorer、macOS Finder、Dolphin、Nautilus、rclone。 |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="GitHubから入手" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Obtainiumから入手" height="40"></a>
</p>

アプリとサーバーは新バージョンが公開されると通知し、KeptBoxの鍵で署名されたリリースのみを信頼します。アップデートはコマンド1つ、またはKeptBoxが自身のプログラムを置き換えられる場合の管理画面のボタン1つで完了します。

## 検証できるセキュリティ

ファイルサーバーは人々にとって最も大切なデータを預かる場所です。だからこそ、上記の主張の裏付けとなるものはすべてこのリポジトリに公開しており、誰でも読んで実行できます。

- **毎コミット前に実行される2,000件以上の自動テスト。** サーバー向けのGoテスト889件（PostgreSQLに対しても全スイートを再実行）、実際のWebアプリを操作するブラウザテスト269件、Androidアプリのテスト903件。すべてのテストに通った変更だけが取り込まれます。
- **テスト自体もテスト済み。** ファイル・アカウント・共有を保護するコードを1ルールずつ意図的に壊し、失敗すべきときにテストが確実に失敗することを検証しています。これまでに100件以上のミューテーションチェックを実施し、それぞれ何を壊したかも記録しています。
- **通常のテストだけでなく攻撃テストも実施。** サインイン、共有リンク、リンク経由のアップロード、暗号化保管庫（Vault）、および外部ユーザーからのファイルを読み込むすべての処理について、突破を試みるテストとレビュー文書を用意しています: [共有機能](../../docs/reviews/2026-11-sharing-review.md)、[保管庫（Vault）](../../docs/reviews/2026-11-vault-review.md)、[初回リリース前のソースコード全体](../../docs/reviews/2026-12-before-release.md)。
- **すべての設計判断を文書化。** 62件の[アーキテクチャ決定記録（ADR）](../../docs/adr/)に、何を選び、どのようなトレードオフがあるかを記しています。
- **過去の失敗も隠さず記録。** [セキュリティの教訓](../../docs/security-lessons.md)と[脅威モデル](../../docs/threat-model.md)を公開しています。
- **脆弱性の報告:** [SECURITY.md](../../SECURITY.md) をご覧ください。

バージョン0.9は、実際の自宅サーバーで毎日使用したうえでの最初の公開版です。外部監査はまだ行われておらず、下記のリストに載っています。どのストレージでもそうであるように、バックアップを取ってください。保存先を指定すれば、KeptBoxが毎晩バックアップを作成します。

**何かおかしい点や足りないものがありますか？** [問題を報告する](https://github.com/keptbox/keptbox/issues/new?template=problem.yml)か、[アイデアを提案してください](https://github.com/keptbox/keptbox/issues/new?template=idea.yml)。すべての報告に目を通します。

## 今後の予定

- **デスクトップアプリ**: Linuxクライアントの正式リリース（オンデマンドファイル対応：サーバー上のすべてのファイルをPC上から一覧でき、開いたときにダウンロード）。その後WindowsとmacOSに対応
- **iOSアプリ**
- **KeptNotes**：メモを自分のフォルダーにある普通の Markdown ファイルとして保存。検索、共有、バックアップ、保管庫もそのまま使えます
- Androidアプリの **Google Play** での公開
- **外部機関によるセキュリティ監査**
- ブラウザ上でのOfficeドキュメント編集（オプション連携）

順序と、意見を伝える方法: [ロードマップ](https://keptbox.github.io/keptbox/ja/about/roadmap)。

## 開発について

KeptBoxは、1人のソフトウェアエンジニアとAIであるClaudeによるチームワークです。エンジニアがKeptBoxとは何か、どう感じられるべきかを決め、実際の自宅サーバーと実機のスマートフォンで毎日動かし、すべてのビルドを試し、不十分な点をフィードバックします。コードの大部分はClaudeが書いています。1つのプロンプトではなく、何百回ものやり取りが今の形に導きました。それを安全にしているのは、誰が書いたかにかかわらずすべての変更が通過する関門です。上記の全テストスイート、ミューテーションチェック、そして各判断の理由を記した文書（[ADR](../../docs/adr/)）。そのどれも鵜呑みにしないでください。テスト、レビュー、決定記録はすべてここにあり、誰でも読んで実行できます。

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

ソースからビルドするにはGo 1.27+、Node.js 24+、およびpnpmが必要です。`make build` で `./bin/kept` が生成され、`tools/check.sh` ですべてのチェックを実行できます。詳しくは [CONTRIBUTING.md](../../CONTRIBUTING.md) をご覧ください。

## KeptBoxを支援する

KeptBoxは無料のオープンソースソフトウェアであり、今後もそれは変わりません。ユーザーが必要とする機能を有料化することはなく、無料機能がペイウォールの向こう側に移されることもありません。広告もテレメトリも投資家もなく、使ってくださる方々の支援で支えられています。もし役に立ったら、継続的な開発を応援していただけると幸いです。

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Buy me a coffeeで支援する" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

暗号資産での支援方法や資金の使い道については [docs/funding.md](../../docs/funding.md) をご覧ください。このリポジトリ内の同ファイルに記載されているアドレスのみを信頼してください。

## ライセンス

- コード: [GNU AGPL v3](../../LICENSE)。自由に利用・改変・ホストできます。配布する場合やネットワークサービスとして提供する場合は、変更点を同じライセンスのもとで公開してください。
- KeptBoxの名称およびロゴは商標であり、コードのライセンスには含まれません: [TRADEMARK.md](../../TRADEMARK.md)。
- コントリビューションは [Contributor License Agreement](../../CLA.md) のもとで受け付けています。

## 謝辞

スクリーンショットとプロモーション動画で使用している写真は [Unsplash](https://unsplash.com) の写真家によるもので、[Lorem Picsum](https://picsum.photos) 経由で取得しています。各写真の撮影者は、[promo/dataset/photos.py](../../promo/dataset/photos.py) が出力する `credits.txt` に記載されています。動画の制作方法については [promo/README.md](../../promo/README.md) をご覧ください。
写真家の皆さま、そしてKeptBoxを支えるオープンソースプロジェクト（Go、SQLite、PostgreSQL、Svelte、Flutter、および `go.mod`、`package.json`、`pubspec.yaml` に記載されたライブラリ）に感謝します。
