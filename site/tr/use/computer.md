---
description: "Windows, macOS veya Linux bilgisayarınızdaki klasörleri KeptBox sunucunuzdakilerle aynı tutun: masaüstü programını kurun, klasörleri seçin, isteğe bağlı dosyalar."
---

# Bilgisayarınızda

Masaüstü programı, bilgisayarınızdaki klasörleri sunucunuzdakiyle aynı tutar ya da yalnızca yedekler. Windows ve Linux'ta (Intel veya AMD işlemcili bilgisayarlarda) ve Mac'lerde çalışır. Ayrıca web uygulaması ve dosyalarınız için bir [ağ sürücüsü](/use/webdav) var.

<Shot name="computer" alt="Dosyaları aynı tutarken masaüstü programı" />

## Windows'a kurma {#install-it-on-windows}

Windows 10 ve sonrası için.

1. [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) dosyasını indirip açın.
2. Windows yükleyiciyi henüz tanımaz ve "Windows bilgisayarınızı korudu" der. **Daha fazla bilgi** düğmesine, ardından **Yine de çalıştır** düğmesine tıklayın.
3. KeptBox sizin hesabınız için kurulur ve açılır. Yönetici yetkisi gerekmez.

## Mac'e kurma {#install-it-on-a-mac}

macOS 13 ve sonrası, Apple veya Intel işlemcili Mac'ler için.

1. [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg) dosyasını indirin, açın ve **KeptBox**'ı **Applications** klasörüne sürükleyin.
2. KeptBox'ı Applications klasöründen açın. macOS onu henüz tanımaz ve açılmadığını söyler. *Çöp Kutusu'na Taşı* yerine **Bitti**'ye tıklayın.
3. **Sistem Ayarları → Gizlilik ve Güvenlik** bölümünü açın, aşağı inip *"KeptBox" engellendi* yazısını bulun ve **Yine de Aç** düğmesine tıklayın. macOS, indirdiğiniz her yeni sürüm için bunu tekrar sorabilir.

## Linux'a kurma {#install-it}

| Sisteminiz | Dosya | Nasıl |
|---|---|---|
| Herhangi bir Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Çalıştırılabilir yapın ve açın |
| Debian 12, Ubuntu 22.04, Mint 21 ve sonrası | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 ve sonrası | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**AppImage** kurulmadan çalışan tek bir dosyadır. Kalabileceği bir yere, örneğin ana klasörünüzdeki *Applications* klasörüne koyun. Sağ tıklayın, özelliklerini açın ve program olarak çalıştırılmasına izin verin (veya `chmod +x KeptBox-x86_64.AppImage`), ardından çift tıklayın. Kendini menüye ekler. FUSE eksik mi diyor? `fuse3` paketini kurun veya `--appimage-extract-and-run` ile başlatın.

### Sistem güncellemelerinizle yeni sürümler {#repository}

KeptBox'ın paket deposunu bir kez ekleyin, bilgisayar programının yeni sürümleri sisteminizin diğer güncellemeleriyle birlikte gelsin. İmzalıdır, bu nedenle sisteminiz bize ait olmayan paketleri reddeder.
KeptBox'ın önceden kurulu olup olmaması fark etmez.

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` ve `zypper`, KeptBox paketlerinin anahtarına güvenilip güvenilmeyeceğini bir kez sorar.

## Başlatın {#start}

1. KeptBox'ı açın ve sunucunuzun adresi ve hesabınızla oturum açın.
2. Neyin eşitleneceğini seçin: tüm dosyalarınız veya bazı klasörler.
3. Pencereyi kapatın. KeptBox tepside, saatin yanında (Mac'te menü çubuğunda) çalışmaya devam eder. Bundan sonra bilgisayarla birlikte başlar; bunu ayarlardan kapatabilirsiniz.

**Sunucuda birden fazla disk mi var?** Klasörün nereye gideceğini **Sunucudaki disk** altından seçin. Bir disk bağlı değilken onun klasörü bekler ve iki tarafta da hiçbir şey silinmez.

Bilgisayarda değiştirdiğiniz şeyler yaklaşık iki saniye sonra sunucuda olur; tersi de geçerlidir.

### İki yönlü eşitleme ya da yalnızca yedekleme {#backup-only}

Bunu her klasör için eklerken seçersiniz; daha sonra **Klasörler** altında değiştirebilirsiniz:

| Ne olur | Eşitle | Yalnızca yedekle |
| --- | --- | --- |
| Bilgisayarda bir dosya yeni eklenir veya değiştirilirse | Sunucuya gider | Sunucuya gider, eski hali [sürümler](/use/undo#old-versions) arasında kalır |
| Bilgisayarda bir dosya silinirse | Sunucudaki çöp kutusuna gider | Sunucuda kalır |
| Sunucuda bir dosya yeni eklenir veya değiştirilirse | Bilgisayara gelir | Gelmez |
| Sunucuda bir dosya silinirse | Bilgisayardan da silinir | Bilgisayarda kalır ve yalnızca siz değiştirdiğinizde tekrar sunucuya gider |

Üçüncü seçenek olan **Kasaya yedekle** ile ilgili bilgileri [aşağıda](#into-the-vault) bulabilirsiniz.

Bunu değiştirmek hiçbir şeyi silmez. Tekrar **Eşitle** seçeneğine döndüğünüzde, yalnızca sunucuda bulunan dosyalar bilgisayara da gelir.

### Yalnızca bazı klasörler veya dosyalar {#only-some}

**Klasörler** altında alt klasörleri dışarıda bırakabilirsiniz: bunlar sunucuda kalır ve burada yer kaplamaz.

**Eşitlenecek dosyalar** (veya **Yedeklenecek dosyalar**) altında, her klasör için hangi dosyaların gideceğini seçersiniz:

- **Yalnızca seçtiklerim**: sadece fotoğraflar, videolar, müzik veya belgeler ya da uzantısına göre dosyalar, örneğin `mp3, flac`.
- **Seçtiklerim dışında hepsi**: bunlar hariç her şey, örneğin `iso, zip`.
- **Gizli dosyalar**: kapattığınızda `.env` veya `.git` gibi dosyalar olduğu yerde kalır.

Bu hiçbir zaman bir dosyayı silmez. Artık eşitlenmeyen bir dosya bilgisayarda ve sunucuda kalır ve onda yapılan değişiklikler artık birinden diğerine gitmez.

**İsteğe bağlı dosyalar** (Linux) her dosyayı gösterir ve açtığınızda dosyayı indirir. `fuse3` gerektirir. Bir klasör eklerken veya daha sonra **Klasörler** altında açabilirsiniz.

### Kasaya {#into-the-vault}

Bir klasörü [kasanıza](/use/vault) yedekleyebilirsiniz. Kasadaki dosyaları sunucu bile okuyamaz. Klasörü eklerken **Kasaya yedekle** seçeneğini seçin ve
kasa parolasını bir kez girin. Bundan sonra kasa kilitliyken bile klasör kendiliğinden yedeklenir.

- Her dosya gönderilmeden önce bilgisayarda şifrelenir. Bilgisayar ne parolayı ne de kasayı açan bir anahtarı saklar. Kasadakileri okuyamaz.
- **Bilgisayarınızdaki dosyalar olduğu gibi kalır** ve bilgisayarı kullanan herkes bu dosyaları okuyabilir. Bilgisayarınızın kaybolma veya çalınma ihtimali varsa diskini de şifreleyin.
- Bilgisayarda sildiğiniz veya adını değiştirdiğiniz dosyalar kasada kalır. Bir dosya değiştiğinde kasada yeni sürümü saklanır.
- Kasadan sildikleriniz kendiliğinden geri gelmez. Ancak bir klasördeki dosyaların tümü kasadan silinirse hepsi yeniden gönderilir.
- Bilgisayarınızı mı kaybettiniz? Tarayıcıda veya uygulamada kasayı açın ve bilgisayarı **Cihazlar** altındaki listeden çıkarın.

Bu işlem, zaten eşitlediğiniz veya yedeklediğiniz bir klasörü kasaya taşımaz. Önce klasörü eşitlemeyi durdurun, sonra **Kasaya yedekle** seçeneğiyle yeniden ekleyin.
Şifrelenmemiş kopyayı hem sunucudan hem de sunucunun çöp kutusundan silin.

## Masaüstü, Belgeler ve Resimler {#own-folders}

İlk sayfada ve **Klasörler** altında bulunan **Bu bilgisayarı yedekle**, bu üç klasörü bir anda sunucunuzda tutar. Oldukları yerde kalırlar. Sunucuda
bilgisayarın adını taşıyan bir klasörün içinde dururlar. Bunlar yalnızca yedeklenir, bu yüzden bilgisayarda sildikleriniz sunucuda kalır; aksini istiyorsanız **Eşitle** seçeneğini seçin. **Dosyalarım** klasörünün tamamını da bu bilgisayarda mı tutuyorsunuz? Bu durumda aynı dosyalar bilgisayarda iki kez yer kaplamasın diye yedeklerin bulunduğu klasör eşitlemenin dışında bırakılır. OneDrive'ın tuttuğu klasörler ve Mac'te Fotoğraflar, Müzik ve TV arşivleri dışarıda bırakılır.

## Pildeyken {#on-battery}

**Ayarlar → Pildeyken duraklat**: bilgisayar yeniden şarja takılana kadar hiçbir şey gönderilmez ve alınmaz. **Devam et** hemen sürdürür.

## Dosya yöneticinizde {#in-your-file-manager}

**Windows'ta ve Mac'te** ayarlarda iki anahtar vardır:

- **Dosyalardaki durum simgeleri**: yeşil bir onay işareti sunucudadır, mavi oklar oraya gidiyor demektir, kırmızı ise tutulamıyor. Mac'te macOS bir kez Sistem Ayarları'nda sorar; sağ tıklamada da bir KeptBox menüsü vardır. Windows'ta bir yönetici bir kez onaylar. Simgeler görünmezse oturumu kapatıp yeniden açın.
- **Disk gibi göster**: KeptBox klasörleriniz Dosya Gezgini'nin solunda ve Bu Bilgisayar'da, ya da Finder'ın kenar çubuğunda.

**Dolphin'de**, KDE'nin dosya yöneticisi, her dosya sunucuda olup olmadığını gösterir ve sağ tıklamada bir KeptBox menüsü vardır. **Ayarlar → Dolphin'de göster** altından açın. KDE Plasma 6 gerektirir.

## Paylaş menüsünde {#in-the-share-menu}

KeptBox klasörlerinizin hiçbirinde olmayan dosyalar bulundukları yerden yüklenebilir. Dosyaları seçin, Paylaş menüsünü açıp KeptBox'ı seçin. Küçük bir pencere
dosyaları gösterir ve sunucunuzda hangi klasöre gideceklerini sorar; son klasörü hatırlar. Sunucudaki hiçbir dosyanın üzerine yazılmaz: adı
zaten kullanılan bir dosyaya numara eklenir.

- **Linux, KDE**: sağ tıklayın, **Paylaş → KeptBox'a yükle**. Önce **Ayarlar → Dolphin'de göster** seçeneğini açın, ardından oturumu bir kez kapatıp yeniden açın. Thunar'da
  **Gönder** altında, Nemo'da sağ tıklama menüsünde, GNOME'un Dosyalar uygulamasında **Betikler** altındadır.
- **Mac**: sağ tıklayın, **Paylaş → KeptBox**. Önce **Ayarlar → Paylaş menüsünde KeptBox** seçeneğini açın.
- **Windows**: sağ tıklayın, **Gönder → KeptBox**. Windows 11'de **Diğer seçenekleri göster** altındadır.

## Yeni sürümler {#new-versions}

Günde bir kez KeptBox GitHub'da yeni bir sürüm arar ve bunu penceresinde gösterir. Bunu ayarlardan kapatabilirsiniz ya da oradaki **Şimdi kontrol et** düğmesine tıklayabilirsiniz. Hiçbir şey kendi kendine kurulmaz:

- İmzası kontrol edildikten sonra **Kur**'a tıkladığınızda AppImage değiştirilir. Ardından **Yeniden başlat**'a tıklayın. AppImageUpdate ve benzeri programlar da onu güncelleyebilir ve yalnızca değişen kısımları indirir.
- Bir Linux paketi, [depoyu](#repository) eklediyseniz sisteminizin güncellemeleriyle birlikte gelir.
- Windows'ta, Mac'te ve depo eklenmeden kurulan bir paket için **İndir** sürümün sayfasını açar. Yenisini ilki gibi kurun.

## Kaldırın {#remove-it}

Windows'ta: **Ayarlar → Uygulamalar → Yüklü uygulamalar → KeptBox → Kaldır**.

Mac'te: ayarlardan **Bilgisayarla birlikte başla** ve **Disk gibi göster** seçeneklerini kapatın, KeptBox'ı menü çubuğundan kapatın ve onu Applications'tan çöp kutusuna taşıyın.

Linux'ta: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` veya `sudo pacman -R keptbox-desktop`. AppImage'ı silin. Eşitlenen klasörleriniz bilgisayarda ve sunucuda olduğu gibi kalır. Ayarlar Linux'ta `~/.config/KeptBox`, Windows'ta `%AppData%\KeptBox`, Mac'te `~/Library/Application Support/KeptBox` içindedir.
