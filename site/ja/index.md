---
layout: home
title: 自分のサーバーで、ファイルと写真をセルフホスト
titleTemplate: KeptBox
description: "KeptBox は、ファイルと写真のための無料・オープンソースのセルフホスト型ホームです。自分だけの小さなサーバー、Web アプリ、写真バックアップ機能付きの Android アプリ、Windows・macOS・Linux 向けのプログラムで構成されています。ファイルと写真だけが必要なら、Nextcloud の代わりになります。"
home:
  badge: 無料・オープンソース
  title: あなたのファイルを、
  accent: 自宅に。
  lead: すべてのファイルと写真を、自分だけの小さなサーバーに。Web でもスマートフォンでも、パソコンでも、選んだ相手とだけ共有できます。
  actions:
    - icon: download
      text: はじめる
      link: /ja/start/docker
    - icon: smartphone
      text: Android アプリ
      link: /ja/download
    - icon: sparkles
      text: AI と一緒にセットアップ
      link: /ja/start/ai
  webAlt: Webアプリのマイファイルページ
  phoneAlt: Android アプリの「ホーム」ページ
  facts:
    - icon: scale
      text: オープンソース、ずっと無料
    - icon: eye-off
      text: 広告なし、追跡なし
    - icon: folder
      text: ディスク上にそのままのファイルで保存
    - icon: cpu
      text: Raspberry Pi でも動作
  featuresTitle: すべてをひとつの場所に。その場所はあなたのもの。
  features:
    - icon: camera
      title: 撮ったそばから写真を保護
      text: Android アプリがカメラや選んだフォルダを、アプリを閉じている間もバックアップします。
      link: /ja/use/phone-backup
    - icon: image
      title: どんな写真もすぐに見つかる
      text: 日付、地図、アルバム、写っている人、写真に書かれた文字から探せます。
      link: /ja/use/photos
    - icon: monitor
      title: パソコンでも
      text: Windows、macOS、Linux 向けのプログラムが、パソコンとサーバーでフォルダーを同じ状態に保つか、バックアップだけを行います。
      link: /ja/use/computer
    - icon: undo-2
      title: 間違えてもやり直せる
      text: ごみ箱、過去のバージョン、そしてフォルダごと元の状態に戻せる Rewind 機能。
      link: /ja/use/undo
    - icon: users
      title: 家族のために設計
      text: ひとりずつのアカウント、共有できるフォルダやアルバム、その他の人にはリンクで共有。
      link: /ja/use/sharing
    - icon: lock
      title: 秘密のファイルは金庫へ
      text: 送信前にデバイス上で暗号化。あなたのサーバーであっても中身は読めません。
      link: /ja/use/vault
    - icon: disc-3
      title: 音楽も楽しめます
      text: アルバム別、アーティスト別に、ジャケット、キュー、スリープタイマー付き。Web でも、スマートフォンでも、オフラインでも楽しめます。
      link: /ja/use/music
    - icon: package
      title: 引っ越しも簡単
      text: Nextcloud、Immich、Google Takeout、Dropbox、NAS から、日付やアルバムもそのまま移行できます。
      link: /ja/use/bring-in
    - icon: hard-drive
      title: いつでも自由に乗り換え
      text: すべてのファイルは普通のフォルダに入った普通のファイル。KeptBox をやめてもすべてそのまま残ります。
      link: /ja/about/leaving
  film:
    title: 72 秒でわかる KeptBox
    text: 実際の画面と、ある家族のストーリー。
    play: 動画を見る
  screensTitle: 画面をのぞいてみる
  android:
    title: いつものアプリのようにスマートフォンで
    text: ライブラリ全体をポケットに。新しい写真は、あなたが帰宅する前に自宅へ届きます。
    points:
      - カメラや WhatsApp などのフォルダをバックグラウンドでバックアップ
      - 選んだファイルをスマートフォンに保存し、オフラインでも閲覧可能
      - 指紋認証でロック解除も可能
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Android 版をダウンロード
    how: インストール方法
    link: /ja/start/android
    scan: "PC でご覧ですか? スマートフォンで読み取ってください。"
    photosAlt: Android アプリの「写真」
    backupAlt: アプリの「バックアップ」ページ
  install:
    title: 数分で使い始められます
    text: "Web アプリもデータベースも入った 1 つのプログラム。Docker なら、これだけです:"
    copy: コピー
    ways:
      - icon: container
        title: Docker
        text: どんな Linux サーバーでも一番かんたんな方法。
        link: /ja/start/docker
      - icon: terminal
        title: Linux と Raspberry Pi
        text: Docker なしで、1 つのファイルとサービスだけで導入。
        link: /ja/start/linux
      - icon: server
        title: CasaOS など
        text: ホームサーバーのアプリページから導入。
        link: /ja/start/home-server
      - icon: sparkles
        title: AI がそばでサポート
        text: 質問に答え、説明しながら、一歩ずつ案内します。
        link: /ja/start/ai
  trust:
    title: 大切なものを預けられる信頼性
    text: 1 人のシニアソフトウェアエンジニアと AI がチームで開発。KeptBox は実際のホームサーバーとスマートフォンで毎日使われており、すべての動作を読んで確認できます。
    numbers:
      - number: "3,800+"
        text: 変更のたびに通過する自動テスト
      - number: "2"
        text: SQLite と PostgreSQL で実行されるサーバー全テスト
      - number: "110+"
        text: 理由とともに記録された設計上の決定
      - number: "0"
        text: 広告、トラッカー、こちらへのアカウント登録
  feedback:
    title: おかしな点や、足りない機能がありますか?
    text: ぜひ教えてください。KeptBox は寄せられた報告のたびに良くなります。技術的な知識は不要です。
    actions:
      - icon: bug
        text: 問題を報告する
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: アイデアを提案する
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: 今後の予定
        link: /ja/about/roadmap
  support:
    title: 誰にでも無料で。気に入った人の応援で続いています。
    text: 広告も投資家もいません。KeptBox が役に立ったら、活動を支えてください。スターや口コミも力になります。
    actions:
      - icon: heart
        text: KeptBox を支援する
        link: /ja/about/support
      - icon: share-2
        text: 友だちに教える
        link: /ja/about/support#share-it
gallery:
  - name: my-files
    text: マイファイル
  - name: phone-files
    text: スマートフォンのマイファイル
    phone: true
  - name: photos
    text: 撮影した日ごとに並ぶすべての写真
  - name: map
    text: 地図上の写真
  - name: share
    text: リンクやユーザーとの共有
  - name: phone-map
    text: スマートフォンの地図
    phone: true
  - name: rewind
    text: "Rewind: ファイルを以前の状態に"
  - name: search
    text: ドキュメントの中身まで検索
  - name: vault
    text: サーバーにも読めない金庫
  - name: administration
    text: ユーザー、ディスク、バックアップ
---
