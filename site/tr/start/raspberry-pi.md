# Raspberry Pi üzerinde

Raspberry Pi 4 veya daha yenisi KeptBox için iyi bir evdir: küçük, sessiz ve açık bırakması ucuzdur. **64 bit** bir
sistem kullanın: `uname -m` çıktısı `aarch64` olmalıdır.

::: tip Yeni
Pi sürümü bir emülatörde çalıştırıldı, henüz çok sayıda gerçek cihazda denenmedi. Sizinkinde bir şey çalışmazsa lütfen
[bize bildirin](https://github.com/keptbox/keptbox/issues).
:::

1. **Bir disk bağlayın** ve dosyalarınız için onu kullanın. Hafıza kartı küçüktür ve zamanla yıpranır; bir USB disk ya da
   SSD daha iyidir. [Hangi disk](/start/disk) sayfası hangi dosya sistemini kullanacağınızı ve açılışta nasıl
   bağlayacağınızı anlatır.
2. **KeptBox'ı kurun**: Pi için en kolayı [Docker ile](/start/docker) kurmaktır; isterseniz sonu `linux-arm64` ile
   biten dosyayla [Docker olmadan](/start/linux) da kurabilirsiniz.
3. Docker olmadan, fotoğraflardaki yüzler ile videoların ve PDF'lerin önizleme resimleri için birkaç sistem paketi
   gerekir:

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Ardından KeptBox'ı yeniden başlatın.

Büyük bir fotoğraf arşivini ilk kez okurken Pi bir süre yoğun çalışır. Bu sırada kullanmaya devam edebilirsiniz.
