# Hataları geri alma

## Çöp kutusu {#the-trash}

Sildikleriniz **Çöp kutusu** içine gider ve orada 30 gün kalır. **Geri yükle** ile geri getirebilirsiniz. [WebDAV](/use/webdav)
üzerinden silinenler de buraya gider. Yalnızca [kasanın](/use/vault) çöp kutusu yoktur.

## Eski sürümler {#old-versions}

Bir dosyanın yerine yenisi konduğunda eskisi saklanır. Önceki bir sürümü görmek, indirmek veya geri yüklemek için dosyaya sağ
tıklayıp **Sürüm geçmişi…** seçeneğini seçin. Sürümler 90 gün boyunca, her dosyanın en yeni üç sürümü ise dosya var olduğu sürece saklanır.

Yöneticiniz her ikisinin de [ne kadar süreyle](/run/settings) saklanacağını değiştirebilir.

## Geri sar {#rewind}

**Geri sar**, dosyalarınızı seçtiğiniz bir andaki haliyle gösterir. Soldaki menüdedir; uygulamada **Ayarlar** içindedir.
Tek bir klasör için klasörün ⋮ menüsünü açıp **Bir tarihe geri dön…** seçeneğini seçin: takvim o zaman bu klasörde bir şeyin değiştiği günleri işaretler.

<Shot name="rewind" alt="Dosyalarım'ın daha önceki bir akşamdaki hali" />

Buradan bir klasörü açın, dosyaların o zamanki haline bakın ve istediğinizi geri getirin. İsterseniz tüm klasör için
**O zamanki haline getir** düğmesine basın. Önce nelerin değişeceğini gösterir ve bu işlemin kendisi de geri alınabilir:
yerine yenisi konanlar sürüm olarak saklanır, daha yeni olanlar ise çöp kutusuna gider.

Bir program binlerce dosyanızı değiştirdiğinde veya şifrelediğinde geri dönmenin yolu budur.

Her şeyi yapamaz:

- Doğrudan sunucu diskinde değiştirilen dosyaların sürümü yoktur. Bunlar listelenir ve dokunulmaz.
- Taşınan ve yeniden adlandırılan dosyalar şu an bulundukları yerde kalır.
- Yalnızca sürümlerin ve çöp kutusunun uzandığı kadar geriye gidebilir.
- *Dosyalarım*'ın tamamını geri almak kasaya ve sonradan eklenen disklere dokunmaz. Bir diski ya da üzerindeki bir klasörü tek başına geri alın.

::: warning Yedek değildir
Bunların hepsi dosyalarınızla aynı disktedir. Bozulan bir disk veya çalınan bir sunucu için [yedek](/run/backups) gerekir.
:::

## Bir anda birçok dosya değiştiğinde {#when-many-files-change-at-once}

Bir program kısa bir süre içinde çok sayıda dosyayı değiştirir ya da silerse KeptBox bunu her sayfanın üstünde ve uygulamada söyler. Buradaki program, bir bilgisayardaki masaüstü istemcisi, WebDAV üzerinden bağlanan bir şey, herkese açık bir bağlantı, paylaşılan bir klasörün bir üyesi ya da doğrudan disk üzerinde çalışan bir şey olabilir. Tarayıcıda ya da uygulamada kendinizin yaptığı işler sayılmaz.

- **Ben yaptım** uyarıyı kaldırır.
- **Geri getir** önce kaç dosyanın geri geleceğini söyler, sonra getirir. Yalnızca uyarının söz ettiği dosyalara dokunulur.

Siz yapmadıysanız önce bunu yapan şeyi durdurun: o bilgisayarı kapatın ya da *Ayarlar → Cihazlar* altından oturumunu kapatın.
