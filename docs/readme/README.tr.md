<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox logosu">

# KeptBox

### Dosyalarınız, evinizde.

Dosyalarınız, fotoğraflarınız, müzikleriniz ve telefon yedekleriniz için kendi özel bulutunuz.<br>
Kendi bilgisayarınızda çalışan küçük bir sunucu ve web, Android, Windows, macOS ve Linux için uygulamalar.<br>
Ücretsiz ve açık kaynak.

[![Son sürüm](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Lisans: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Sunucu: Go](https://img.shields.io/badge/server-Go-00add8)
![Uygulamalar: Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![Sponsor](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptboxı-destekleyin)

[English](../../README.md) · **Türkçe** · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Bu bir çeviridir; referans İngilizce README dosyasıdır.*

**[Belgeler](https://keptbox.github.io/keptbox/tr/)** ·
[Başlayın](#bir-dakikada-başlayın) ·
[Özellikler](#neler-sunuyor) ·
[Uygulamalar](#uygulamalar) ·
[Güvenlik](#kontrol-edebileceğiniz-güvenlik) ·
[Yol haritası](#sırada-ne-var) ·
[Destek](#keptboxı-destekleyin)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Web uygulamasındaki dosyalar ve klasörler">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>boşta bellek kullanımı</td>
    <td align="center"><b>1 program</b><br>kurulacak veritabanı yok</td>
    <td align="center"><b>10 dil</b><br>ve sizin dilinize de açık</td>
    <td align="center"><b>3.800+ test</b><br>her değişiklikten önce</td>
    <td align="center"><b>0</b><br>reklam, izleyici, ücretli plan</td>
  </tr>
</table>

## Neden KeptBox

- 📱 **Telefonunuz kendini yedekler.** Kamera, WhatsApp ve seçtiğiniz herhangi bir klasör, arka planda kendi diskinize yedeklenir.
- 🖼️ **Her fotoğrafı kolayca bulun.** Zaman çizelgesi, fotoğraflardaki kişiler, harita, albümler, anılar ve fotoğraftaki yazılara göre arama.
- 💻 **Bilgisayarınız da dahil.** Windows, macOS ve Linux için bir program, klasörlerinizi her iki tarafta aynı tutar ya da yalnızca yedekler.
- 🗂️ **Dosyalarınız sıradan dosyalar olarak kalır.** Diskinizdeki normal klasörlerde durur ve her programla açılabilir. KeptBox'ı kullanmayı bıraksanız bile her şey yerli yerinde kalır.
- 🪶 **Eski bir bilgisayar için bile yeterince hafif.** Boşta yaklaşık 60 MB bellek kullanır. Bir Raspberry Pi 4 veya 1 GB bellekli bir sunucu fazlasıyla yeterlidir.
- ⏪ **Yanlışlıkla mı sildiniz? Geri dönün.** Çöp kutusu, eski sürümler ve bir klasörün tamamını daha önceki bir tarihteki haline getiren Rewind.
- 🔒 **Gerçekten gizli.** Geçiş anahtarları, iki adımlı giriş ve sunucunuzun bile okuyamadığı şifreli bir kasa.
- 👨‍👩‍👧 **Tüm aile için tasarlandı.** Her kişi için ayrı hesap ve depolama limiti, paylaşılan klasörler ve albümler, ayrıca parolalı ve bitiş tarihli bağlantılar.
- 🚚 **Taşınması kolay.** Nextcloud, ownCloud, Immich, Dropbox, Google Takeout veya bir NAS'tan her şeyi getirin.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="KeptBox web uygulamasının Fotoğraflar sayfası: bir ailenin tarihe göre sıralanmış fotoğraf zaman tüneli"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Harita üzerinde fotoğraflar"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Dosyalarım"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Parolalı ve bitiş tarihli bir paylaşım bağlantısı"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: dosyalarınızın önceki hali"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="Sunucunun okuyamadığı kasa"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Android uygulamasının ana ekranı: boş alan, son fotoğraflar ve dosyalar">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Telefondaki dosyalarım">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Uygulamanın Yedekleme sayfası">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Android uygulamasının Fotoğraflar bölümü">
</p>

<p align="center"><sub>Kurgusal bir ailenin arşivi. Fotoğraflar Unsplash kaynaklıdır (bkz. <a href="#teşekkürler">Teşekkürler</a>).</sub></p>

## Bir dakikada başlayın

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

`http://<your server>:8080` adresini açın ve hesabınızı oluşturun. Hepsi bu kadar: dosyalarınız `./data/files/<username>/` dizinindedir.

Docker kullanmıyor musunuz veya evinizin dışından erişmek mi istiyorsunuz? **[Belgeler](https://keptbox.github.io/keptbox/tr/)** her yöntemi adım adım gösterir.

## Neler sunuyor

| | |
|---|---|
| **Fotoğraf ve videolar** | Güne, aya ve yıla göre zaman çizelgesi, fotoğraflardaki kişiler, harita, albümler, önceki yıllarda aynı güne ait anılar, hareketli fotoğraflar, slayt gösterisi, döndürme ve kırpma. Fotoğraflardaki yazıları arayabilirsiniz. Bu özelliği açarsanız yüzler ve yazılar kendi sunucunuzda tanınır (daha fazla bellek gerekir). |
| **Temizlik** | Birbirine çok benzeyen fotoğraflar, bulanık çekimler, ekran görüntüleri, aynı dosyanın kopyaları, en büyük ve en eski dosyalar. Nelerin silineceğine siz karar verirsiniz. |
| **Telefon yedeklemesi** | Yeni fotoğraf ve videolarla istediğiniz klasörler arka planda yedeklenir. Her dosya bir kez gönderilir, yükleme kesilirse kaldığı yerden devam eder. Yalnızca Wi-Fi kullanabilir, mobil veriyi sınırlayabilir, klasörleri albüme veya tarihe göre düzenleyebilirsiniz. Sunucudaki kopyayla karşılaştırma tamamlanınca telefonda yer açabilirsiniz. |
| **Dosyalar** | Kaldığı yerden devam eden her boyutta yükleme, ada ve belge içeriğine göre arama, favoriler. PDF, Word, Excel, PowerPoint, video, müzik, Markdown, arşivler ve 3B modeller doğrudan tarayıcıda açılır. |
| **Bilgisayarlar** | Windows, macOS ve Linux'ta klasörler eşitlenir ya da yalnızca yedeklenir. Dosyaların üzerinde durum simgeleri görünür. Linux'ta dosyalar istenirse yalnızca açıldığında indirilir. Diğer sistemler için WebDAV var. |
| **Müzik** | Albüme, sanatçıya ve klasöre göre şarkılarınız, kapak resimleri, çalma sırası, uyku zamanlayıcısı ve telefonda çevrimdışı dinleyebileceğiniz şarkılar. |
| **Paylaşım** | Parolalı, bitiş tarihli ve indirme sınırı olan bağlantılar, başkalarının dosya yükleyebileceği bağlantılar ve sunucunuzdaki kişilerle paylaştığınız klasör ve albümler. |
| **Gizlilik** | Şifreli kasa, kilitli klasör, geçiş anahtarları, iki adımlı giriş ve her program için ayrı bir uygulama parolası. |
| **Geri al** | Çöp kutusu, eski sürümler ve bir klasörün tamamı için Geri sar. |
| **Çalıştırma** | Herkese ayrı hesap ve depolama sınırı, içinde dosya olanlar da dahil birden fazla disk, her gece başka bir diske ya da şifreli olarak buluta yedekleme, imzalı güncellemeler. Dahili SQLite veya isterseniz PostgreSQL. |

**[Tüm özellikler](https://keptbox.github.io/keptbox/start/features)** listesinde her özellik için ayrı bir sayfaya bağlantı var.

## Uygulamalar

En yeni sürüm **0.10.10** ([yenilikler](../releases/0.10.10.md)).

| | |
|---|---|
| **Web** | Her şey, herhangi bir tarayıcıda. Sunucuyla birlikte gelir. |
| **Android** | APK dosyası [Sürümler](https://github.com/keptbox/keptbox/releases/latest) sayfasındadır ve Obtainium onu güncel tutar. F-Droid ve Google Play yakında geliyor. |
| **Linux** | Klasörleri bilgisayarınızda aynı tutar ya da yalnızca yedekler, dosyalar istendiğinde indirilir: AppImage, .deb, .rpm ve Arch, [Sürümler](https://github.com/keptbox/keptbox/releases/latest) sayfasında. [Nasıl kurulur](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | Windows 10 ve sonrası için eşitleme ve yedekleme programı, dosyalarınızda durum simgeleriyle: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | macOS 13 ve sonrası, Apple ve Intel için eşitleme ve yedekleme programı: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone, iPad** | Tarayıcıda web uygulaması. iPhone ve iPad'e özel uygulama geliştiriliyor. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="GitHub'dan edinin" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Obtainium'dan edinin" height="40"></a>
</p>

## Kontrol edebileceğiniz güvenlik

- Her değişiklik uygulanmadan önce sunucu, web uygulaması ve Android uygulaması için **3.800'den fazla otomatik test** çalıştırılır.
- **Testler de test edilir.** Dosyaları, hesapları ve paylaşımları koruyan kod, bir testin bunu yakaladığından emin olmak için bilerek bozulur.
- **Kendimiz saldırıyoruz.** Giriş, paylaşım bağlantıları, yüklemeler ve kasa için sisteme sızmaya çalışan testler vardır ve
  [yazılı incelemeler](../../docs/reviews/) nelerin bulunduğunu ve düzeltildiğini anlatır.
- **Güncellemeler imzalıdır,** önce veritabanının bir kopyasını alır ve daha yeni bir sürüme ait veritabanına asla dokunmaz.
- **Hiçbir şey gizli değildir.** [Tehdit modeli](../../docs/threat-model.md), [başkalarının yaşadığı ihlallerden çıkarılan dersler](../../docs/security-lessons.md)
  ve [her kararın gerekçesi](../../docs/adr/) bu depodadır.

Dosyalarınızı nerede saklarsanız saklayın, ikinci bir kopyasını tutun. Yer gösterirseniz KeptBox her gece yedek alır. Bir açık mı buldunuz? [SECURITY.md](../../SECURITY.md) dosyasına bakın.

## KeptBox'ın dilinizi konuşmasına yardım edin

KeptBox İngilizce, Türkçe, Arapça, Çince, Fransızca, Almanca, Japonca, Portekizce, Rusça ve İspanyolca konuşur. Bunların sekizi
makine çevirisiyle yapıldığı için ana dili o dil olan biri neyin daha doğal durabileceğini hemen fark eder. **Programcı olmanıza gerek yok:**
[bir cümleyi nasıl düzelteceğinizi veya dilinizi nasıl ekleyeceğinizi burada bulabilirsiniz](https://keptbox.github.io/keptbox/tr/about/translating).

Bir şey çalışmıyor ya da eksik mi? [Sorun bildirin](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) veya
[fikir önerin](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Her bildirim okunur.

## Sırada ne var

Windows'ta istendiğinde indirilen dosyalar · bir iOS uygulaması · F-Droid ve Google Play · dışarıdan bir güvenlik denetimi ·
düz dosya olarak saklanan notlar. Sıralama ve söz sahibi olmanın yolu için: [yol haritası](https://keptbox.github.io/keptbox/tr/about/roadmap).

## Kim geliştiriyor

KeptBox'ın ne olacağına ve nasıl hissettireceğine karar veren bir kıdemli yazılım mühendisi, onu her gün gerçek bir ev sunucusunda ve gerçek telefonlarda kullanır. Her değişiklik aynı testlerden ve incelemelerden geçer ve bunların tamamı burada okunabilir ve çalıştırılabilir.

Kendiniz mi derlemek istiyorsunuz? Go 1.27+, Node.js 24+ ve pnpm ile `make build` komutu `./bin/kept` dosyasını oluşturur. Değişiklik yapmak için: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## KeptBox'ı destekleyin

KeptBox ücretsizdir ve öyle kalacaktır: ücretli plan yok, reklam yok, yatırımcı yok. İşinize yarıyorsa devam etmesine yardımcı olabilirsiniz:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Bana bir kahve ısmarla" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Kripto" height="36"></a>
</p>

Yalnızca bu depodaki [docs/funding.md](../../docs/funding.md) dosyasında listelenen ödeme yöntemlerine güvenin.

## Lisans

- Kod: [GNU AGPL v3](../../LICENSE). Özgürce kullanın, değiştirin ve barındırın. Dağıtırsanız veya
  ağ hizmeti olarak sunarsanız, değişikliklerinizi aynı lisans altında yayınlayın.
- KeptBox adı ve logosu ticari markadır, kod lisansı kapsamında değildir:
  [TRADEMARK.md](../../TRADEMARK.md).
- Katkılar [Katkıda Bulunan Lisans Sözleşmesi](../../CLA.md) kapsamında kabul edilir.

## Teşekkürler

Ekran görüntülerindeki ve tanıtım videosundaki fotoğraflar [Unsplash](https://unsplash.com) üzerindeki fotoğrafçılara aittir ve
[Lorem Picsum](https://picsum.photos) üzerinden sunulur. Her fotoğrafı kimin çektiği
[promo/dataset/photos.py](../../promo/dataset/photos.py) tarafından oluşturulan `credits.txt` dosyasında listelenir.
Videonun nasıl yapıldığı: [promo/README.md](../../promo/README.md).
Kendilerine ve KeptBox'ın üzerine inşa edildiği açık kaynak projelere teşekkürler: Go, SQLite, PostgreSQL,
Svelte, Flutter ile `go.mod`, `package.json` ve `pubspec.yaml` dosyalarında listelenen kütüphaneler.
