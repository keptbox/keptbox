# KeptBox nedir

KeptBox dosyalarınızı ve fotoğraflarınızı size ait bir makinede tutar: eski bir bilgisayar, küçük bir sunucu ya da bir
Raspberry Pi. Bunları evden ya da izin verdiğiniz herhangi bir yerden tarayıcıda, Android uygulamasında veya bilgisayarınızdaki bir klasörde açarsınız.

<Shot name="files" alt="Web uygulamasında belgelerden oluşan bir klasör" />

## Neler sunar {#what-you-get}

- **Dosyalar**: klasörler, kesintiden sonra kaldığı yerden süren her boyutta yüklemeler, ada ve belge içeriğine göre
  arama, ayrıca tarayıcıda resim, video, müzik, PDF ve Office dosyalarının önizlemeleri. [Daha fazla](/use/files)
- **Fotoğraflar**: tüm fotoğraflarınız tarihe göre, harita üzerinde, albümlerde ve içlerindeki kişilere göre. Ara özelliğiyle fotoğraflardaki yazıları,
  *Temizlik* ile aynı fotoğrafın fazla kopyalarını bulabilirsiniz. [Daha fazla](/use/photos)
- **Telefon yedeklemesi**: kamera ve seçtiğiniz herhangi bir klasör, arka planda. [Daha fazla](/use/phone-backup)
- **Bilgisayarınız**: Windows, macOS ve Linux için klasörleri aynı tutan ya da yalnızca yedekleyen bir program. [Daha fazla](/use/computer)
- **Müzik**: web'de ve telefonda albüme ve sanatçıya göre şarkılarınız. [Daha fazla](/use/music)
- **Paylaşım**: parolalı ve bitiş tarihli bağlantılar, diğer hesaplarla paylaşılan klasörler ve albümler. [Daha fazla](/use/sharing)
- **Geri dönüş yolu**: çöp kutusu, eski sürümler ve dosyalarınızı daha önceki bir gündeki hâliyle gösteren Geri sar.
  [Daha fazla](/use/undo)

Daha fazlası için [tüm özelliklere](/start/features) göz atın.

## Nasıl çalışır {#how-it-works}

Sunucu tek bir programdır: `kept`. Web uygulaması ve veritabanı içindedir, bu yüzden çalıştırmanız gereken başka bir
şey yoktur. Dosyalarınız veri klasöründeki `files/<username>/` içinde sıradan dosyalar olarak durur. Oraya başka
yollarla kopyaladığınız dosyalar birkaç saniye içinde görünür.

## Neler gerekir {#what-you-need}

- 64 bit PC veya ARM işlemci üzerinde Linux çalıştıran, açık kalan bir makine. Bir Raspberry Pi 4 veya 1 GB bellek yeterlidir.
- Dosyalarınız için yeri olan bir disk ve kopyaları için ikinci bir disk.
- Yaklaşık on dakika.

## Dosyalarımı ona emanet edebilir miyim? {#can-i-trust-it-with-my-files}

Gerçek bir ev sunucusunda ve gerçek telefonlarda her gün kullanılıyor ve her değişiklikten önce 3.800'den fazla otomatik test geçiyor. Dosyalarınız diskte sıradan dosyalar olarak kalır, böylece
hiçbir şey KeptBox'ın içinde kilitli kalmaz. Yine de, her diskte olduğu gibi, bir [yedeğiniz](/run/backups) olsun: yer gösterirseniz KeptBox her gece kendisi alır.
Dosyalarınızı nasıl koruduğu ve bunu kendiniz nasıl kontrol edebileceğiniz: [Gizlilik ve güvenlik](/about/security). Bir sorun mu var? [Bize bildirin](/about/help).

Sıradaki adım: [Docker ile kurun](/start/docker) veya [Docker olmadan kurun](/start/linux).
