# Raspberry Pi で使う

Raspberry Pi 4 以降は KeptBox にぴったりの環境です。小さくて静かで、つけっぱなしにしても電気代がかかりません。**64 ビット**の OS を使ってください。`uname -m` を実行して `aarch64` と表示される必要があります。

::: tip 新規対応
Raspberry Pi 向けビルドはエミュレーター上で動作確認していますが、実機での実績はまだ多くありません。お使いの環境でうまく動かないことがあれば、[ぜひお知らせください](https://github.com/keptbox/keptbox/issues)。
:::

1. **ディスクを接続して**ファイル保存用に使います。メモリーカードは容量が小さく劣化も早いため、USB ディスクや SSD がおすすめです。使うファイルシステムや起動時のマウント方法は、[ディスクの選び方](/start/disk)を参照してください。
2. **KeptBox をインストールします**。Raspberry Pi では [Docker でインストール](/start/docker)するのがいちばん簡単です。[Docker なしでインストール](/start/linux)する場合は、末尾が `linux-arm64` のファイルを使います。
3. Docker を使わない場合、写真の顔認識や動画・PDF のサムネイル作成のために、システムのパッケージをいくつかインストールする必要があります。

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   そのあと、KeptBox を再起動してください。

大量の写真ライブラリを初めて読み込むときは、Raspberry Pi の処理がしばらく忙しくなりますが、その間もそのまま使い続けられます。
