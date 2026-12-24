# よくある質問

### 無料ですか？ {#is-it-free}

はい。KeptBox は AGPL-3.0 ライセンスのフリーソフトウェアです。必要な機能が有料になることはなく、無料の機能が後から有料化されることもありません。お役に立ったら、[開発を支援する](https://github.com/keptbox/keptbox#support-keptbox)こともできます。

### iPhone やパソコン向けのアプリはありますか？ {#is-there-an-app-for-iphone-for-my-computer}

Windows、macOS、Linux には、[フォルダーを同じ状態に保つプログラム](/use/computer)があります。iPhone ではブラウザーから Web アプリをお使いください。アプリは[ロードマップ](/about/roadmap)に入っています。

### 他のプログラムから同じフォルダを使い続けられますか？ {#can-i-keep-using-the-folder-with-other-programs}

はい。`files/<username>/` の中のファイルは自由に変更でき、KeptBox が自動的に追従します。ただし、そこで変更されたファイルは過去のバージョンが残りません。変更が終わったあとに KeptBox が気づく仕組みだからです。

### どんな環境で動きますか？ {#where-can-it-run}

64 ビットプロセッサーを搭載した Linux サーバーで動きます。Ubuntu、Debian、Fedora などに対応しており、PC、Raspberry Pi、レンタルサーバーのいずれでも構いません。Docker が動く 64 ビットプロセッサーの NAS でも、同じイメージで動作するはずです。

### インターネットなしでも使えますか？ {#does-it-work-without-the-internet}

はい。自宅のネットワーク内だけで、すべての機能が使えます。地図の画像を表示するときだけはインターネット接続が必要です。

### 複数人で使えますか？ {#can-several-people-use-it}

はい。ひとりずつ専用のファイル領域を持つ[アカウント](/run/people)を作成でき、フォルダやアルバムを[共有](/use/sharing)することもできます。

### ディスクがいっぱいになったらどうなりますか？ {#what-happens-when-the-disk-is-full}

完全に満杯になる少し手前でアップロードが拒否されるようになっています。データベースへの書き込みができなくなるのを防ぎ、サインインして不要なファイルを削除できる余地を残すためです。

### 誰が作っていますか？ {#who-makes-it}

1 人のシニアソフトウェアエンジニアと、AI の Claude がチームを組んで作っています。エンジニアが KeptBox のあるべき姿や使い心地を決め、実際の自宅サーバーやスマートフォンで毎日使いながらすべてのビルドを試し、納得できない点があれば差し戻します。KeptBox は、そうしたやり取りを何百回と重ねて生まれました。

すべての変更は全テストを通過する必要があり、設計上の判断はすべて[理由とともに記録されている](https://github.com/keptbox/keptbox/tree/main/docs/adr)ため、その品質をご自身で確かめていただけます。
