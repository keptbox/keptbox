# Gizlilik ve güvenlik

## Sunucunuzdan dışarı ne gider {#what-leaves-your-server}

Siz ya da dosyalarınız hakkında projeye hiçbir şey gitmez: telemetri yok, hesap yok, reklam yok. Sunucunun kendisi dışarıdan yalnızca şunları ister:

| Ne | Kimden | Nasıl kapatılır |
|---|---|---|
| Yeni bir sürüm çıkıp çıkmadığı, günde bir kez | GitHub | *Yönetim → Sunucu → Güncellemeler* veya `KEPT_UPDATE_URL=off` |
| Yüzler, videolar ve PDF'ler için gereken programlar, bir kez (Docker'da değil) | GitHub ve PyPI | `KEPT_HELPERS=off` |
| Yüz modelleri, bir kez | GitHub | `KEPT_FACES=off` |
| Fotoğraflardaki yazıları okuyan modeller, bir kez, yalnızca bunu açarsanız | Hugging Face | Kapalı bırakın: *Yönetim → Fotoğraflar ve arama* |
| Buluta yedekleme veya dosya getirme | Seçtiğiniz hizmet | Kurmayın |

Tarayıcınız veya telefonunuz, siz izin verdikten sonra [harita](/use/photos#the-map) görüntülerini OpenStreetMap'ten, uydu görüntülerini ise Esri'den
alır.

## Neler koruyor {#what-protects-it}

- Parolalar Argon2id hash'i olarak saklanır ve tahmin denemeleri yavaşlatılır. [Geçiş anahtarları ve iki adımlı giriş](/use/signing-in) de vardır.
- Ev ağınızda HTTPS kullanmıyorsanız telefon uygulaması ve bilgisayar programı herhangi bir şey göndermeden önce gerçekten sizin sunucunuza bağlandıklarından emin olur. Başka bir Wi-Fi ağında
  sunucunuzun evdeki adresi başkasının cihazına ait olabilir.
- Her yükseltmeden önce veritabanı kopyalanır ve eksik bir disk hiçbir zaman dosyaların silindiği şeklinde yorumlanmaz.
- Güncellemeler yalnızca projenin anahtarıyla imzalanmışsa yüklenir.

## Nasıl denetleniyor {#how-it-is-checked}

- **Testlerle.** Sunucu, web uygulaması ve Android uygulaması için 3.800'den fazla test var. Her değişiklikten önce hepsi çalıştırılır. Dosyaları ve hesapları koruyan kod, testlerin
  hatayı yakalayıp yakalamadığını görmek için kasıtlı olarak bozulur.
- **Saldırarak.** Girişi, bağlantıları, yüklemeleri ve kasayı kırmaya çalışan testler ve yazılı [incelemeler](https://github.com/keptbox/keptbox/tree/main/docs/reviews) vardır.
- **Kullanarak**, her gün, gerçek bir ev sunucusunda ve gerçek telefonlarda.
- **Sizin gözünüzle.** Tüm kod ve [her kararın gerekçesi](https://github.com/keptbox/keptbox/tree/main/docs/adr) herkese açık.

## Sizin sorumluluğunuzda olanlar {#what-is-up-to-you}

- **Sıradan dosyalar sunucunun diskinde şifrelenmez.** Düz dosyalar olarak kalırlar, böylece her zaman sizin olurlar. Diskin çalınma ihtimali varsa onu şifreleyin ve en özel dosyaları [kasada](/use/vault) tutun.

[Tehdit modeli](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md), bir sunucuya kimlerin saldırabileceğini,
önlerinde nelerin durduğunu ve nelerin durmadığını tek tek ele alır.

## Bir sunucu çalıştırıyorsanız {#if-you-run-a-server}

1. HTTPS olmadan açık internete açmayın. En basit güvenli yol [Tailscale](/start/outside#tailscale-simplest-private) kullanmaktır.
2. Yönetici için iki adımlı girişi açın.
3. Başka bir yerde [yedek](/run/backups) tutun.
4. Bir güvenlik düzeltmesi çıktığında [güncelleyin](/run/updates). KeptBox bunları her sayfanın en üstünde gösterir.

## Bir açık mı buldunuz? {#found-a-flaw}

Lütfen herkese açık bir sorun kaydı açmayın. Deponun
[Security sekmesindeki](https://github.com/keptbox/keptbox/security) **Report a vulnerability** düğmesini kullanın.
Neler bekleyebileceğinizi [SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) açıklar.
