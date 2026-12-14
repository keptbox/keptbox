<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox logosu">

# KeptBox

### Dosyalarınız, evinizde.

Dosyalarınız ve fotoğraflarınız için hızlı, gizli ve kendi sunucunuzda barındırabileceğiniz bir yuva:<br>
bir web uygulaması, bir Android uygulaması ve tamamen size ait küçük bir sunucu.

[![Son sürüm](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Lisans: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Sunucu: Go](https://img.shields.io/badge/server-Go-00add8)
![Uygulamalar: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Sponsor](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptboxu-destekleyin)

[English](../../README.md) · **Türkçe** · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Bu bir çeviridir; İngilizce README esas alınır.*

**[Dokümantasyon](https://keptbox.github.io/keptbox/tr/)** ·
[Başlangıç](#bir-dakikada-başlayın) ·
[Özellikler](#neler-sunar) ·
[Uygulamalar](#uygulamalar) ·
[Güvenlik](#doğrulayabileceğiniz-güvenlik) ·
[Yol haritası](#sırada-ne-var) ·
[Destek](#keptboxu-destekleyin)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Web uygulamasındaki dosya ve klasörler">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="Tarayıcıda açılmış bir Word belgesi"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="Ada göre ve belgelerin içinde arama"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="Parola ve bitiş tarihi olan bir paylaşım bağlantısı"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="Sunucunun okuyamadığı kasa"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Geri sar: dosyalarınızın o günkü hâli"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="KeptBox web uygulamasının Fotoğraflar sayfası: bir ailenin fotoğraflarının tarihe göre zaman tüneli"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="Harita üzerinde fotoğraflar"></td>
    <td><img src="../../docs/assets/music.jpg" alt="Tarayıcıda çalınan müzik"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="Kişiler, diskler ve yedekler"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Android uygulamasının ana ekranı: boş alan, son fotoğraflar ve dosyalar">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Telefonda dosyalarım">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Uygulamanın Yedekleme sayfası">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Android uygulamasının Fotoğraflar bölümü">
</p>

<p align="center"><sub>Kurgusal bir ailenin arşivi. Fotoğraflar Unsplash'ten alınmıştır (bkz. <a href="#teşekkürler">Teşekkürler</a>).</sub></p>

---

KeptBox dosyalarınızı ve fotoğraflarınızı kendi evinizde tutar: dosyalarınız
kendi diskinizde durur, fotoğraflarınız telefonunuzdan yedeklenir, ailenizle paylaşım yaparsınız ve
arada başka hiç kimse olmaz. Reklam yok, telemetri yok, bizde hesap açmanız gerekmez.

Televizyonun altındaki küçük kutu için tasarlandı: **tek bir program; veritabanı sunucusu yok,
Redis yok, cron yok**. Bir Raspberry Pi 4 veya 1 GB'lık bir VPS yeterlidir.

## Neden KeptBox

| | |
|---|---|
| 🗂️ **Dosyalarınız sıradan dosya olarak kalır** | Her dosya diskinizde normal bir dosyadır. KeptBox kullanmayı bıraksanız bile klasörleriniz yerli yerinde durur. Bir dosya yöneticisi, rsync veya SMB ile dosya kopyalayın; saniyeler içinde görünür. |
| ⚡ **Tek bir küçük program** | Web uygulamasını da içinde barındıran tek bir Go ikili dosyası. Kurulacak, güncellenecek veya ayakta tutulacak başka hiçbir şey yok. |
| 🛡️ **Verilerinize zarar veremeyen güncellemeler** | Her yeni sürüm, veritabanını değiştirmeden önce bir kopyasını alır, önceki herhangi bir sürümden yükseltme yapabilir ve daha yeni bir sürüme ait veritabanına dokunmayı reddeder. Gerçek eski derlemelerden kalan veri klasörleriyle test edilir. |
| 🗑️ **Hiçbir şey sessizce silinmez** | Her şey çöp kutusuna gider, eski sürümler saklanır ve bir klasör herhangi bir tarihteki haline döndürülebilir. Bağlı olmayan bir disk hiçbir zaman "her şey silindi" olarak algılanmaz. |
| 🔄 **Doğru çalışan eşitleme** | Sunucuda kararlı dosya kimlikleri, revizyonlar ve değişiklik günlüğü tutulur. Yeniden adlandırmalar izlenir, çakışmalarda her iki sürüm de saklanır, yarıda kalan yüklemeler kaldığı yerden devam eder. |
| 🔒 **Tasarımı gereği gizli** | Geçiş anahtarları (passkey), iki adımlı giriş, sunucunun okuyamadığı şifreli kasa, parola ve son kullanma tarihli paylaşım bağlantıları. |

## Neler sunar

**Dosyalar**: klasörler, her boyutta kaldığı yerden devam edebilen yüklemeler, çöp kutusu, sürümler,
belirli bir tarihe geri dönme, favoriler, ada göre ve belgelerin içinde arama; görsel, video, ses,
PDF, metin, arşiv ile Word, Excel ve PowerPoint dosyalarının doğrudan tarayıcıda önizlenmesi.

**Fotoğraflar**: tarihe göre zaman tüneli, harita, başkalarıyla paylaşılan albümler ve
fotoğraflarınızdaki kişilerin kendi sunucunuzda tespit edilip gruplanması.

**Telefon yedekleme**: kamera ve seçtiğiniz herhangi bir klasör (WhatsApp dahil) arka planda
yedeklenir; telefondaki albümler albüm olarak korunur.

**Paylaşım**: parola ve bitiş tarihli bağlantılar, diğer hesaplarla paylaşılan klasörler, albümler.

**Aile yöneticisi için**: depolama kotalı hesaplar, birden fazla disk (ortak veya kişi başına bir
disk), ikinci bir diske şifreli yedekleme, SQLite veya PostgreSQL (KeptBox kendisi kurup
çalıştırabilir), her dosya yöneticisi ve rclone için WebDAV, Google Takeout, Dropbox, Immich ve diğer
WebDAV sunucularından içe aktarma.

**Diller**: İngilizce ve Türkçenin yanı sıra Almanca, Arapça, Çince, Fransızca, İspanyolca,
Japonca, Portekizce ve Rusça (makine çevirisi). [Yanlış olanı düzeltmeye yardım edin](https://keptbox.github.io/keptbox/tr/about/translating) ya da kendi dilinizi ekleyin.

## Bir dakikada başlayın

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

`http://<your server>:8080` adresini açın ve yönetici hesabını oluşturun. Dosyalarınız
`./data/files/<username>/` dizininde saklanır.

Evinizin dışından HTTPS ile erişim için: Tailscale (en kolayı), Cloudflare Tunnel, Caddy veya nginx;
her biri için test edilmiş bir yapılandırma mevcuttur. **[Dokümantasyon](https://keptbox.github.io/keptbox/tr/)**
bunları, her özelliği, yedeklemeleri, güncellemeleri ve sorun gidermeyi kapsar.
[Kurulum kılavuzu](../../docs/install.md) tek sayfa olarak burada da duruyor.

## Uygulamalar

| | |
|---|---|
| **Web** | Her şey, herhangi bir tarayıcıda. Sunucuyla birlikte gelir. |
| **Android** | Dosyalar, fotoğraflar, yedekleme, çevrimdışı dosyalar, kasa ve paylaşım. APK dosyası [Sürümler](https://github.com/keptbox/keptbox/releases/latest) sayfasında yer alır ve Obtainium uygulamayı güncel tutar. Google Play ve F-Droid yakında geliyor. |
| **Masaüstü** *(yakında)* | Klasörler bilgisayarınız ile sunucunuz arasında çift yönlü olarak eşit tutulur. Şu anda her dosyanın saklanıp saklanmadığını gösteren Dolphin entegrasyonuyla Linux önizlemesi test ediliyor; ardından Windows ve macOS gelecek. Bkz. [sırada ne var](#sırada-ne-var). |
| **iOS** | Geliştirme aşamasında. |
| **Diğer her şey** | WebDAV: Windows Explorer, macOS Finder, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="GitHub'dan edinin" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Obtainium'dan edinin" height="40"></a>
</p>

Uygulama ve sunucu yeni bir sürüm çıktığında size haber verir ve yalnızca KeptBox anahtarıyla
imzalanmış sürümlere güvenir. Güncellemek tek bir komuttur; KeptBox'ın kendi programını
değiştirebildiği yerlerde ise Yönetim bölümündeki tek bir düğme yeter.

## Doğrulayabileceğiniz güvenlik

Bir dosya sunucusu insanların en değerli verilerini tutar; bu nedenle yukarıdaki iddiaların
arkasındaki her şey, okumanız ve çalıştırmanız için bu depoda yer alır:

- **Her commit öncesinde çalışan 2.000'den fazla otomatik test.** Sunucu için 889 Go testi (tüm test
  paketi ikinci kez PostgreSQL üzerinde çalıştırılır), gerçek web uygulamasında gezinip tıklayan 269
  tarayıcı testi ve Android uygulaması için 903 test. Bir değişiklik ancak bunların tamamı geçtikten
  sonra kabul edilir.
- **Test edilen testler.** Dosyaları, hesapları ve paylaşımları koruyan kod, her seferinde bir kural
  olmak üzere bilerek bozulur ve gerektiğinde bir testin başarısız olduğu kanıtlanır: şu ana kadar
  neyi bozduğu tek tek belgelenmiş yüzden fazla mutasyon kontrolü yapılmıştır.
- **Yalnızca test edilmekle kalmaz, saldırı senaryolarına da tabi tutulur.** Giriş, paylaşım
  bağlantıları, bağlantı üzerinden yüklemeler, kasa ve yabancı kaynaklardan dosya okuyan tüm bileşenler
  için sistemi zorlayan testler ve yazılı incelemeler bulunur:
  [paylaşım](../../docs/reviews/2026-11-sharing-review.md),
  [kasa](../../docs/reviews/2026-11-vault-review.md),
  [tüm kaynak kodu, ilk sürümden önce](../../docs/reviews/2026-12-before-release.md).
- **Her karar yazılıdır.** 62 [mimari karar kaydı](../../docs/adr/), neyin seçildiğini ve bunun
  bedelinin ne olduğunu açıklar.
- **Hatalar da yazılıdır.** [Güvenlik dersleri](../../docs/security-lessons.md) ve bir
  [tehdit modeli](../../docs/threat-model.md).
- **Güvenlik açığı bildirme:** bkz. [SECURITY.md](../../SECURITY.md).

Sürüm 0.9, gerçek bir ev sunucusunda her gün kullanıldıktan sonra çıkan ilk herkese açık sürüm.
Dışarıdan bir denetim henüz yapılmadı ve aşağıdaki listede duruyor. Her depolamada olduğu gibi
yedeğinizi tutun: KeptBox'a bir yer verirseniz her gece kendisi bir yedek alır.

**Bir şeyler ters mi gitti, yoksa eksik mi?** [Sorun bildirin](https://github.com/keptbox/keptbox/issues/new?template=problem.yml)
ya da [bir fikir önerin](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Her bildirim okunur.

## Sırada ne var

- **Masaüstü uygulaması**: isteğe bağlı dosyalar özelliğiyle (sunucudaki her şey bilgisayarınızda
  görünür, açıldığında indirilir) Linux istemcisinin test aşamasından çıkması; ardından Windows ve macOS
- **iOS uygulaması**
- **KeptNotes**: notlar kendi klasörlerinde düz Markdown dosyaları olarak durur; arama, paylaşım, yedek
  ve kasa onlarda da çalışır
- Android uygulamasının **Google Play** sürümü
- **Bağımsız bir güvenlik denetimi**
- İsteğe bağlı bir entegrasyon olarak ofis belgelerinin tarayıcıda düzenlenmesi

Sırası ve nasıl söz sahibi olacağınız: [yol haritası](https://keptbox.github.io/keptbox/tr/about/roadmap).

## Nasıl geliştiriliyor

KeptBox, bir yazılım mühendisi ile bir yapay zekâ olan Claude'un ortak işidir. KeptBox'ın ne olduğuna
ve nasıl hissettirmesi gerektiğine mühendis karar verir; onu her gün gerçek bir ev sunucusunda ve
gerçek telefonlarda çalıştırır, her derlemeyi dener ve yeterince iyi olmayanı geri gönderir. Kodun
çoğunu Claude yazar. Buraya tek bir istemle değil, böyle yüzlerce turla geldi. Onu güvenli kılan şey,
kim yazmış olursa olsun her değişikliğin geçtiği kapıdır: yukarıdaki tüm test paketi, mutasyon
kontrolleri ve her karar için yazılı bir gerekçe ([ADR'ler](../../docs/adr/)). Bunların hiçbiri için
sadece sözümüze güvenmeyin: testler, incelemeler ve karar kayıtlarının tamamı okumanız ve çalıştırmanız
için burada.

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

Kaynak koddan derlemek için Go 1.27+, Node.js 24+ ve pnpm gerekir: `make build` komutu `./bin/kept`
dosyasını üretir, `tools/check.sh` tüm kontrolleri çalıştırır. Bkz. [CONTRIBUTING.md](../../CONTRIBUTING.md).

## KeptBox'u destekleyin

KeptBox özgür ve açık kaynaklıdır ve öyle kalacaktır: insanların ihtiyaç duyduğu özellikler hiçbir
zaman ücretli olmayacak ve hiçbir ücretsiz özellik ödeme duvarının arkasına alınmayacaktır. Reklam
yok, telemetri yok, yatırımcı yok: masraflarını onu kullanan kişiler karşılar. İşinize yarıyorsa
devam etmesine yardımcı olabilirsiniz:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Bana bir kahve ısmarlayın" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Kripto bağışları ve gelirlerin nereye harcandığı: [docs/funding.md](../../docs/funding.md). Yalnızca
bu depodaki söz konusu dosyada yer alan adreslere güvenin.

## Lisans

- Kod: [GNU AGPL v3](../../LICENSE). Özgürce kullanın, değiştirin ve barındırın. Dağıtırsanız veya
  bir ağ hizmeti olarak sunarsanız, değişikliklerinizi aynı lisans altında yayımlayın.
- KeptBox adı ve logosu ticari markalardır ve kod lisansı kapsamında değildir:
  [TRADEMARK.md](../../TRADEMARK.md).
- Katkılar [Katkıda Bulunan Lisans Sözleşmesi](../../CLA.md) kapsamında kabul edilir.

## Teşekkürler

Ekran görüntülerindeki ve tanıtım videosundaki fotoğraflar [Unsplash](https://unsplash.com)
üzerindeki fotoğrafçılara aittir ve [Lorem Picsum](https://picsum.photos) aracılığıyla sunulmaktadır.
Her bir fotoğrafı kimin çektiği [promo/dataset/photos.py](../../promo/dataset/photos.py) tarafından
oluşturulan `credits.txt` dosyasında listelenir. Videonun nasıl yapıldığı:
[promo/README.md](../../promo/README.md).
Teşekkür ederiz; ayrıca KeptBox'un üzerine inşa edildiği açık kaynaklı projelere de teşekkürler: Go,
SQLite, PostgreSQL, Svelte, Flutter ve `go.mod`, `package.json` ile `pubspec.yaml` dosyalarında
listelenen kütüphaneler.
