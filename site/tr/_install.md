# KeptBox Kurulumu

KeptBox, yanında başka servis çalıştırmayı gerektirmeyen tek bir programdır. Bir Raspberry Pi 4
ya da 1 GB belleğe sahip bir VPS yeterlidir. Dosyalarınız veri klasöründe normal dosyalar olarak saklanır.

- [1. Başlatma](#1-start-it): Docker ya da systemd ile çalıştırılabilir dosya
- [2. İlk adımlar](#2-first-steps)
- [3. Dışarıdan erişim](#3-reaching-it-from-outside): Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Dosya yöneticilerini ve rclone'u bağlama (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Yedekleme](#5-backups)
- [6. Güncelleme ve geri dönme](#6-updating-and-rolling-back)
- [7. Ayarlar](#7-settings)
- [8. Sorun giderme](#8-troubleshooting)

## 1. Başlatma {#_1-start-it}

### Docker ile (önerilen) {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # ya da: podman compose up -d
```

`http://<this machine>:8080` adresini açın. Dosyalar `./data/files/<username>/` içine kaydedilir.

Sunucu hiçbir zaman root olarak çalışmaz; `./data` klasörünün sahibi olan kullanıcıyla çalışır. Docker'ın
root olarak oluşturduğu yeni bir klasör ilk başlatmada uid 1000 kullanıcısına verilir (`KEPT_UID` ve `KEPT_GID`
ile başka bir kullanıcı seçilebilir). Root'a ait olan ve içinde zaten dosya bulunan bir `./data` klasörü
reddedilir: `sudo chown -R` ile doğru kullanıcıya devredin.

Root yetkisiz Podman (Fedora ve benzerleri) kullanıyorsanız `kept` servisine iki şey ekleyin: birimin
sonuna `:Z` (`- ./data:/data:Z`), yoksa SELinux kapsayıcının `./data` klasörüne girmesini engeller; bir de
`userns_mode: keep-id`, böylece sunucu sizin kullanıcınızla çalışır ve `./data` içindeki dosyalar yalnızca
Podman'ın bildiği bir numaraya değil size ait kalır. `podman-compose up -d` de aynı dosyayı okur.

compose.yml ayrıca Linux'un diğer diskleri bağladığı `/mnt` ve `/media` dizinlerini de bağlar: birden fazla
disk varsa kurulumun ilk sayfası dosyalarınızın hangi diske konacağını sorar ve dosyalar oradaki bir `keptbox`
klasöründe tutulur (`./data` ise ona işaret eden küçük bir dosya tutar). KeptBox'ın oraya yazabilmesi gerekir:
diskin klasörünü KeptBox'ın çalıştığı kullanıcıya verin (`KEPT_UID` başka bir şey söylemiyorsa uid 1000). SELinux
(Fedora) kullanırken kapsayıcı bu diskleri yalnızca `kept` servisinde `security_opt: [label=disable]` varsa
görebilir; `/mnt` üzerine asla `:Z` koymayın, aksi hâlde tüm diski yeniden etiketler. Her şeyi `./data`
içinde tutmak için bu iki satırı kaldırın.

<!-- #endregion docker -->

### Docker olmadan (systemd) {#without-docker-systemd}

<!-- #region systemd -->

Bu komutlar 64 bit sistemli bir bilgisayar veya Raspberry Pi için en yeni
[sürümü](https://github.com/keptbox/keptbox/releases/latest) indirir, doğrular ve `kept` adıyla kaydeder:

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Ardından kendi kullanıcısıyla bir servis hâline getirin:

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> Servis, Tailscale veya bir ters vekil arkasında kullanılmak üzere `127.0.0.1:8080` adresini dinler. KeptBox'ı
> ağınızdaki diğer makinelerden açmak için `KEPT_LISTEN` değerini `:8080` yapın: `sudo systemctl edit keptbox`
> komutunu çalıştırıp aşağıdaki iki satırı ekleyin ve servisi yeniden başlatın.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

Servis yalıtılmıştır: yalnızca `/srv/kept` dizinine yazabilir. Başka diskler kullanmak için
[Diskler ve systemd servisi](#disks-and-the-systemd-service) bölümüne bakın.

<!-- #endregion systemd -->

### Hangi disk {#which-disk}

<!-- #region which-disk -->

KeptBox her şeyi tek bir klasörde tutar: dosyalarınız, eski sürümleri ve veritabanı. Varsayılan olarak bu,
programın çalıştığı diskteki `./data` klasörüdür. Bu disk küçükse ya da bir hafıza kartıysa ve daha büyük
bir disk bağlıysa verileri büyük diske koyun. Böylece hafıza kartı da yıpranmaz.

Mevcut bir sunucuyu `/mnt/hdd/keptbox` klasörüne taşımak için önce sunucuyu durdurun, sonra Docker ile şunu çalıştırın:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

Ya da systemd servisiyle (yukarıdaki klasör `kept` kullanıcısına ait olmalı ve servisin
[oraya yazmasına izin verilmelidir](#disks-and-the-systemd-service)):

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

Bu komut boş alanı denetler, her şeyi kopyalar, her baytı karşılaştırır ve ancak ondan sonra yeni yere geçer.
Başlatma komutunuz aynı kalır: `./data` artık yeni yeri gösteren küçük bir dosya tutar. Eski kopya, siz
`kept move --remove-old` ile silene kadar yerinde durur. Birden fazla diski olan yeni bir sunucuda, klasörü
`--data-dir` ya da `KEPT_DATA_DIR` ile önceden belirtmediyseniz web uygulamasının ilk sayfası verilerin nerede
tutulacağını sorar. `KEPT_ASK_DISK=true` ayarı, belirtilen klasörden başlayarak bunu yine de sorar: Docker
imajı bunu ayarlar; başlangıç olarak `/data` alınır ve compose.yml'nin bağladığı diskler arasından seçim yapılabilir.

| Dosya sistemi | Kullanılır mı? | Bilmeniz gerekenler |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Evet, en iyi seçim | Sahipler, izinler ve günlükleme |
| NTFS | Evet | Windows ile paylaşılan bir disk için uygundur. Dosya sahipliği olmadığından makineye giriş yapabilen herkes dosyaları okuyabilir. Her iki Linux sürücüsüyle (`ntfs3` ve `ntfs-3g`) test edilmiştir |
| exFAT | Yalnızca zorunluysanız | Sahiplik ve günlükleme yoktur: elektrik kesintisi ya da diski çekip çıkarmak zarar verebilir |
| FAT32 | Hayır | 4 GB'tan büyük dosyaları tutamaz |
| NFS, SMB ve diğer ağ sürücüleri | Hayır | Veritabanı burada dosya kilitlerine güvenemez, bu yüzden hasar görebilir |

KeptBox veritabanını açarken diski kendisi test eder. Disk hızlı modu desteklemiyorsa daha yavaş bir mod
kullanılır ve günlükte bu belirtilir.

**Diski açılışta bağlayın.** Yolunun değişmemesi için `/etc/fstab` dosyasına `UUID=` ve `nofail` ile ekleyin.
Disk yoksa KeptBox başlamaz ve nedenini söyler; yerine boş bir sunucu oluşturmaz. systemd servisi ise
denemeyi sürdürür ve disk bağlanınca başlar. Disk başka bir yol altında geri gelirse
`kept move --found /new/path/keptbox` komutunu çalıştırın.

**Sunucu çalışırken disk kaybolursa** hiçbir şey kaybolmaz. Uygulamalar ve web sayfası diskin erişilemediğini
gösterir, sistem diskine hiçbir şey yazılmaz ve disk geri geldiğinde her şey yeniden çalışır.

**Veritabanı için SSD, dosyalar için sabit disk (isteğe bağlı).** Tek diskiniz varsa ya da KeptBox'ın tamamı büyük bir diskteyse
bu adımı atlayın. Her şey eskisi gibi veri klasöründe kalır. İki tür disk de varsa `KEPT_FAST_DIR` ile SSD'de bir klasör belirtin ve
sunucuyu yeniden başlatın. KeptBox önce veritabanını, ardından fotoğraflarınızın küçük resimlerini oraya taşır. Dosyalarınız yerinde kalır.
Böylece listelere bakarken, arama yaparken ve fotoğrafları gezerken SSD kullanılır. Biri bir dosya açana kadar sabit disk uyuyabilir.

Docker kullanıyorsanız `compose.yml` dosyasına şunları ekleyin.

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

systemd servisini kullanıyorsanız `sudo install -d -o kept -g kept /ssd/keptbox` ile klasörü oluşturup sahipliğini kept kullanıcısına verin.
Ardından `sudo systemctl edit keptbox` komutunu çalıştırıp şu satırları ekleyin.

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

Küçük resimler fotoğraf başına yaklaşık yarım megabayt, 10.000 fotoğraf için yaklaşık 5 GB yer kaplar. Veritabanının günlük kopyaları
dosyalarınızla aynı diskte kalır. Böylece tek bir disk bozulduğunda veritabanını ve kopyalarını birden kaybetmezsiniz.

- İki klasör bir bütündür. Elle kopyalamak için sunucuyu durdurup ikisini de kopyalayın. Kopyayı aslıyla aynı anda çalıştıracaksanız
  `KEPT_FAST_DIR` ile hızlı diskteki klasörün kopyasını belirtin. KeptBox kopyayı asıl veritabanıyla başlatmaz.
- Ayarı kaldırsanız da veritabanı orada kalır. `KEPT_FAST_DIR=off` veritabanını veri klasörüne geri taşır.
  Başka bir klasör belirtirseniz veritabanı oraya taşınır.
- Klasör yoksa KeptBox başlamaz ve nedenini söyler. Boş bir veritabanıyla başlamaz.
- Bu ayarı desteklemeyen eski bir sürüme dönmeden önce KeptBox'ı bir kez `KEPT_FAST_DIR=off` ile başlatın.
- SSD bozulursa dosyalarınız ve veritabanının günlük kopyaları diğer disktedir. KeptBox'ı durdurun, veri klasöründeki
  `.kept/fast` dosyasını silin ve `.kept/backups` içindeki en yeni dosyayı `.kept/db.sqlite` olarak kopyalayın. KeptBox'ı yeniden
  başlatırken `KEPT_FAST_DIR` ile yeni SSD'de bir klasör belirtin ya da bu ayarı kaldırın. Hesaplar, paylaşımlar ve ayarlar o günkü hâline döner.
  KeptBox'ın kendi PostgreSQL sunucusunu kullanıyorsanız `.kept/database` dizinini de silin ve dosyayı kopyadan oluşturmak için
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite` komutunu çalıştırın. Yönetici sayfasından tekrar PostgreSQL'i seçebilirsiniz.

**Birden fazla diski tek disk gibi kullanma.** KeptBox tek bir klasör kullandığından diskleri Linux tarafında
birleştirin: LVM, btrfs veya ZFS. Yansıtmalı düzende alanın yarısı karşılığında bir disk bozulsa bile
hiçbir şey kaybolmaz. Yansıtma olmadan birleştirildiğinde tek bir diskin kaybı her şeyin kaybolmasına yol açabilir.
Yansıtma bir yedek değildir. `mergerfs` ve Unraid paylaşımları (`/mnt/user`) dosyalar için uygundur ama veritabanı için uygun değildir.
Verileriniz bunlardan birindeyse `KEPT_FAST_DIR` ile veritabanını önbellek diskine ya da bir SSD'ye taşıyın.

<!-- #endregion which-disk -->

## 2. İlk adımlar {#_2-first-steps}

<!-- #region first-steps -->

1. Adresi açın. İlk ziyarette sizden **yönetici hesabını oluşturmanız**, ardından fotoğraflardaki yüzlerin nasıl bulunacağını seçmeniz istenir (sunucunun belleğine uygun olanı zaten seçilidir).
2. *Ayarlar → Hesap → Yönetim → Kişiler → Kişi ekle* altından erişim vereceğiniz kişileri, isterseniz bir depolama
   sınırıyla ekleyin. Kimse kendi başına kayıt olamaz.
3. İsteğe bağlı: parmak izinizle ya da telefonunuzla giriş yapmak için bir **geçiş anahtarı**
   (*Ayarlar → Hesap → Geçiş anahtarları*) ekleyin. Bunun için alan adıyla HTTPS gerekir:
   [Dışarıdan erişim](#3-reaching-it-from-outside) bölümüne bakın.

`data/files/<username>/` içine başka yollarla (dosya yöneticisi, rsync, SMB) kopyaladığınız dosyalar
saniyeler içinde görünür; eklenen bir diske konulanlar da öyle. Klasörün kendisi bir ağ paylaşımıysa
(NFS, SMB), KeptBox değişiklikleri 15 dakikada bir kontrol eder.

<!-- #endregion first-steps -->

## 3. Dışarıdan erişim {#_3-reaching-it-from-outside}

<!-- #region outside -->

Ev ağınızda düz `http://192.168.x.x:8080` adresi şu iki durum dışında her şey için çalışır:

- **geçiş anahtarları**: tarayıcılar bunlara yalnızca HTTPS üzerinden alan adıyla (ya da `localhost` üzerinde) izin verir;
- **Windows Dosya Gezgini'nden WebDAV**: Windows parolaları yalnızca HTTPS üzerinden gönderir.

Ev dışından erişmek ve HTTPS kullanmak için aşağıdakilerden birini seçin:

> [!NOTE]
> Bir tarayıcı KeptBox'a bir kez HTTPS üzerinden ulaştığında, KeptBox ona (bir yıl boyunca HSTS ile)
> o sunucu adı için bir daha düz `http://` kullanmamasını söyler. Aynı sunucu adını sonradan
> düz HTTP'ye döndürmek o tarayıcılarda çalışmaz; düz HTTP için başka bir ad (veya IP adresi)
> kullanın. Alan adınızdaki diğer adlar bundan etkilenmez.

> [!WARNING]
> Aşağıdaki her yöntem `KEPT_TRUST_PROXY=true` ayarını açar: bu durumda KeptBox, bir isteğin nereden geldiği
> konusunda vekil sunucunun söylediğine güvenir. Ona vekil sunucu dışında hiçbir şeyin erişmesine izin verme:
> `compose.yml` içinde `ports: ["127.0.0.1:8080:8080"]`, Docker olmadan `KEPT_LISTEN=127.0.0.1:8080`. Açık
> bırakılırsa aynı ağdaki herkes bu başlığı kendisi yazabilir ve yanlış parolalardan sonraki bekleme süresini aşabilir.
> Telefonun doğrudan ev adresini de kullanıyorsa portun ağında açık kalması gerekir: bu durumda mesele o ağda
> kimin olduğudur.

### Tailscale (en basiti, özel) {#tailscale-simplest-private}

Yalnızca kendi cihazlarınız erişebilir ve hiçbir port açılmaz. Tailscale yönetim konsolunda
MagicDNS ve HTTPS sertifikalarını etkinleştirin, sonra sunucuda şunu çalıştırın:

```sh
tailscale serve --bg 8080
```

KeptBox artık cihazlarınızda normal HTTPS portunda `https://<machine>.<tailnet>.ts.net` adresindedir:
adreste `:8080` olmaz ve Tailscale IP'si kullanılmaz. (Port eklerseniz KeptBox'ın düz HTTP'sine ulaşırsınız
ve tarayıcılar `ERR_SSL_PROTOCOL_ERROR` hatası verir.) `tailscale serve status` nelerin sunulduğunu gösterir.
Şunları ayarlayın:

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (herkese açık, açık port yok) {#cloudflare-tunnel-public-no-open-ports}

`cloudflared` ile `http://localhost:8080` adresine bir tünel oluşturup ona bir alan adı verin.
`KEPT_TRUST_PROXY=true` ve `KEPT_PUBLIC_URL=https://your.hostname` ayarlarını yapın.

> [!NOTE]
> Cloudflare'in ücretsiz planında tek bir istek en fazla 100 MB olabilir. Web uygulamasından
> yapılan yüklemeler bundan etkilenmez: 32 MB'lık parçalar hâlinde gönderilir. Tünel üzerinden
> 100 MB'tan büyük tek bir WebDAV yüklemesi ise başarısız olur. Bunlar için web uygulamasını veya Tailscale'i kullanın.

### Caddy ile kendi alan adınız {#your-own-domain-with-caddy}

Caddy sertifikayı kendisi alır ve yeniler. Alan adınızın DNS kaydını sunucuya yönlendirin ve
80 ile 443 portlarını açın. Ardından [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile) dosyasını kullanın:

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

`KEPT_TRUST_PROXY=true` ve `KEPT_PUBLIC_URL=https://kept.example.com` ayarlarını yapın.

### nginx ile kendi alan adınız {#your-own-domain-with-nginx}

[`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf) dosyasını kullanın. nginx'in varsayılanları
bir dosya sunucusu için uygun değildir ve o dosyadaki şu satırlar önemlidir:

| Ayar | Neden |
|---|---|
| `client_max_body_size 0` | Varsayılan değer (1 MB) neredeyse her yüklemeyi reddeder |
| `proxy_request_buffering off` | Yüklemeler önce vekil sunucuda tutulmak yerine doğrudan akar |
| `proxy_buffering off` | Anlık güncellemeler ve indirmeler akış hâlinde iletilir |
| `proxy_read_timeout 1h` | Uzun yüklemeler ve boşta bekleyen anlık güncelleme bağlantıları için |
| `proxy_set_header Host $host` | Geçiş anahtarları ve bağlantılar gerçek sunucu adına ihtiyaç duyar |
| `proxy_set_header X-Forwarded-Proto $scheme` | Güvenli çerezler ve geçiş anahtarları bağlantının HTTPS olduğunu bilmelidir |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox'ın parola tahminlerini yavaşlatmak ve telefonun evde mi yoksa uzakta mı olduğunu anlamak için isteğin kimden geldiğini bilmesi gerekir |

`KEPT_TRUST_PROXY=true` ve `KEPT_PUBLIC_URL=https://kept.example.com` ayarlarını yapın.

Her iki yapılandırma da çalışan bir sunucu önünde test edilmiştir: 200 MB yüklemeler (web ve
WebDAV), anlık güncellemeler, güvenli çerezler, geçiş anahtarları ve sahte bir `X-Forwarded-For`
başlığıyla doğru istemci adresleri.

<!-- #endregion outside -->

## 4. Dosya yöneticilerini ve rclone'u bağlama (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

*Ayarlar → Dosyalar → Uygulama parolaları (WebDAV)* altından her cihaz için bir parola oluşturun. Size
sunucu adresi (`https://…/dav/`), kullanıcı adınız ve parola verilir. Hesap parolanız WebDAV için çalışmaz.

- **Windows:** Dosya Gezgini → Bu Bilgisayar → Ağ sürücüsüne bağlan → "Bir Web sitesine bağlan…".
  Yalnızca HTTPS.
- **macOS:** Finder → Git → Sunucuya Bağlan (⌘K).
- **Linux:** Dolphin: `webdavs://host/dav/`; Nautilus, *Diğer Konumlar*: `davs://host/dav/`.
- **rclone:** `rclone config` → WebDAV → satıcı **`owncloud`**. Bu satıcıyla dosya zamanları
  korunur ve değişen dosyalar güvenilir biçimde bulunur. "other" ile rclone yalnızca boyutları karşılaştırır.

WebDAV üzerinden silmek dosyaları çöp kutusuna taşır; böylece bir istemcinin yaptığı hata geri alınabilir.

<!-- #endregion webdav -->

## 5. Yedekleme {#_5-backups}

<!-- #region backups -->

Tüm veri klasörünü yedekleyin. Dosyalarınızı (`files/`) ve KeptBox'ın durumunu
(`.kept/`: veritabanı, eski sürümler, çöp kutusu) içerir.

1. KeptBox çalışırken güvenli olan tutarlı bir veritabanı kopyası alın:
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   Kopyanın yolunu (`.kept/backups/` içinde) ekrana yazar.
2. Ardından veri klasörünü herhangi bir yedekleme aracıyla, örneğin restic ile kopyalayın:
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Dosyalar sıradan dosyalar olduğundan herhangi bir araçla tek başlarına da geri yüklenebilirler. Her şeyi
geri yüklemek için KeptBox'ı durdurun, veri klasörünü yerine koyun ve `.kept/db.sqlite` dosyasını
1. adımdaki kopyayla değiştirin (`KEPT_FAST_DIR` kullanıyorsanız `.kept/fast` dosyasını da silin). PostgreSQL'de bu kopya bir `.keptdump.gz` dosyasıdır: bunu
`kept database copy --from <copy> --to postgres://…` komutuyla boş bir veritabanına aktarın.

<!-- #endregion backups -->

### Web uygulamasından yedekleme {#backups-from-the-web-app}

<!-- #region backups-web -->

Yönetici, *Yönetim → Depolama ve yedekleme* altından yerleri ekler: bu sunucudaki başka bir disk ya da
[rclone](https://rclone.org)'un desteklediği 70 kadar bulut hizmetinden biri. Ardından her kişi
*Ayarlar → Dosyalar → Yedekleme* altından kendi yedeğini açar ve yeri seçer. Yedeklemeler her gece
yöneticinin seçtiği saatte (değiştirilmedikçe sunucu saatiyle 03:00'te) çalışır ve yalnızca yeni ya da
değişen dosyaları gönderir. Yedekleme penceresi her yerde ne kadar boş alan olduğunu ve çalışmanın nasıl ilerlediğini gösterir.

**Disk üzerinde** yedek, KeptBox olmadan da açılabilen sıradan dosyalardır; silinen ve değişen dosyalar
30 gün saklanır. Şifrelemek isteğe bağlıdır. **Bulutta** ise her zaman yalnızca sizin bildiğiniz bir parolayla şifrelenir.

**Diğer bulutlar.** Sunucuda, KeptBox'ın çalıştığı kullanıcıyla bir kez `rclone config` çalıştırın. Hizmet
ardından Yönetim → Depolama ve yedekleme → Bir bulut hizmeti altında görünür. rclone hizmete doğrudan bağlandığı için
hiçbir şeyi disk olarak bağlamanız gerekmez. Sunucuda tarayıcı yoksa rclone tarayıcı kullanmak isteyip istemediğinizi sorduğunda `n` yanıtını verin.
Ardından rclone, tarayıcısı olan bir bilgisayarda hangi komutu çalıştıracağınızı gösterir.

**Docker ile** kurulumda rclone imajın içindedir. `compose.yml` dosyasının bulunduğu klasörde şu komutu çalıştırın:

```sh
docker compose exec kept rclone config
```

KeptBox'ı başka bir yolla (CasaOS, Umbrel, `docker run`) başlattıysanız `docker exec -it <container> rclone config` çalıştırın.
Ayarlar ve hizmete giriş bilgileri veri klasöründeki `.kept/rclone` içinde saklanır. Böylece yeni bir imaja geçtiğinizde ya da
`kept move` çalıştırdığınızda kaybolmazlar.

Mevcut rclone ayarlarınızı kullanmak için `rclone.conf` dosyasını tek başına bağlamayın. Dosyanın bulunduğu **klasörü**
bağlayın ve dosyanın yerini belirtin:

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

KeptBox'ın çalıştığı kullanıcının (`KEPT_UID` ile değiştirilmediyse uid 1000) bu klasöre yazma izni olmalı.
rclone her oturum yenilemesinde eski dosyanın yerine yenisini koyar. Tek başına bağlanan bir dosyanın yerine
yenisi konamaz. Bu durumda oturum süresi dolunca yedekleme durur.

**Dosyaları geri getirme.** Yedekleme penceresinde Geri getir'i ve bir tarihi seçin. Dosyalar Dosyalarım içinde
yeni bir klasör olarak geri gelir ve orada hâlihazırda bulunan hiçbir şey değişmez. Yeni bir sunucuda ya da
yeniden kurulumdan sonra: aynı yeri ekleyin, Yedekleme penceresini açın, Daha eski bir yedeği geri getir'i
seçin ve parolayı girin. Buluttaki bir yedek yalnızca parolasıyla açılabilir: onu bu sunucudan başka bir yerde saklayın.
Diskteki şifresiz yedek için parola gerekmez. Yeniden kurulumdan sonra dosyalarınızı diskteki `<your username>/files` klasöründen
elle geri kopyalayabilirsiniz. KeptBox bu klasöre dokunmaz ve yeni hesabın yedeğini onun yanında ayrı bir klasöre kaydeder.

Dosyalarınızın yedeği hesapları, paylaşımları, çöp kutusunu ya da eski sürümleri içermez. Bunlar için
veritabanının bir kopyasını da (`kept backup`) saklayın.

<!-- #endregion backups-web -->

## 6. Güncelleme ve geri dönme {#_6-updating-and-rolling-back}

<!-- #region updating -->

Kurulumda ya da Yönetim sayfasında kapatmadıysanız (veya sunucuyu `KEPT_UPDATE_URL=off` ile başlatmadıysanız)
KeptBox günde bir kez GitHub'a daha yeni bir sürüm çıkıp çıkmadığını sorar. Sunucunuz hakkında hiçbir bilgi
gönderilmez: GitHub yalnızca bir sunucunun sorduğunu ve hangi adresten geldiğini görür. Yönetici yeni sürümü
kenar çubuğunun altındaki sürüm numarasının yanında sessiz bir satır olarak ve *Yönetim → Sunucu → Güncellemeler* altında
görür. Yalnızca bir güvenlik açığını kapatan düzeltme her sayfanın üstünde şerit olarak gösterilir. Yalnızca
KeptBox'ın içine gömülü anahtarla imzalanmış sürümlere güvenilir.

Docker kullanırken `compose.yml` dosyasının bulunduğu yerde imaj güncellenir:

```sh
docker compose pull && docker compose up -d
```

Docker olmadan, KeptBox'ın çalıştığı kullanıcının programı değiştirebildiği durumlarda Yönetim sayfasındaki
**Şimdi güncelle** düğmesi parolanızı aldıktan sonra güncellemeyi kurar ve KeptBox'ı kendiliğinden yeniden başlatır.
Yukarıdaki systemd servisinde ise buna bilerek izin verilmez: program root'a aittir ve servis yalnızca kendi
verilerine yazabilir. Orada sayfa bunun yerine şu komutu gösterir:

```sh
sudo kept update --check    # yalnızca daha yeni bir sürüm olup olmadığını söyler
sudo kept update
sudo systemctl restart keptbox
```

Güncelleme sırasında istenen sayıda sürüm atlanabilir. Veritabanını değiştirmeden önce KeptBox
`.kept/backups/db-v<old version>-<time>.sqlite` konumuna bir kopya kaydeder. Daha yeni bir sürümün yazdığı
veritabanı eski bir sürüm tarafından asla açılmaz; bunun yerine sunucu başlamayı reddeder.

Docker ile geri dönmek için KeptBox'ı durdurun, o yedeği `.kept/db.sqlite` üzerine kopyalayın ve
önceki imajı başlatın.

`kept update` yalnızca daha yeni bir sürümü kurar. Yeni derleme eskisinin yerine geçmeden önce denenir ve
eskisi yanında kalır. Komut sunucuyu sizin yerinize yeniden başlatmaz. `--from`, interneti olmayan bir
sunucu için yerel bir dosya dahil başka bir sürüm bildirimini belirtebilir.

Docker olmadan geri dönmek için önce sunucuyu durdurun:

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # root'un geri koydukları yeniden servisin olur
sudo systemctl start keptbox
```

Yeni sürüm veritabanını yükselttiyse bu komut durur ve durumu açıklar. Yükseltmeden önce alınan kopyayı
geri koymak için `--restore-database` ekleyin: o zamandan beri değişen hesaplar, paylaşımlar ve ayarlar da
eski hâline döner. O zamandan beri kapatılan cihaz oturumları kapalı kalır, silinen uygulama parolaları ve bağlantılar
geri gelmez. Klasörden çıkarılan kişiler de yeniden erişim kazanmaz. Güncel parolalar geçerli kalır. O zamandan beri
kilitli klasöre taşıdığınız fotoğraflar eski yerlerine döner. Bunları yeniden kilitli klasöre taşıyın. Sonradan eklenen dosyalar
diskte kalır ve bir sonraki taramada bulunur. Şu anki veritabanı da yanında `.before-rollback-<time>` adıyla saklanır.

Veritabanı kopyasını elle geri koyarsanız cihazlar, bağlantılar ve parolalar da kopyanın alındığı günkü hâline döner.
Sunucu başladıktan sonra bunları gözden geçirin.

Tek bir veri klasörü üzerinde iki sunucu çalışamaz: ikincisi başlamayı reddeder.

<!-- #endregion updating -->

## 7. Ayarlar {#_7-settings}

<!-- #region settings -->

Tüm ayarların çalışan varsayılanları vardır. Bunları ortam değişkeni olarak verin (bayraklar için
`kept serve -h`).

Bir anahtar `on` ve `off` ya da `true`, `false`, `yes`, `no`, `1` ve `0` alır. Sunucu başlangıçta hangi ayarı
okuyamadığını ve onun yerine ne kullandığını söyler. Yalnızca bir şeyin ne zaman silineceğini belirleyen ikisi, `KEPT_TRASH_DAYS` ve `KEPT_VERSION_DAYS`,
bir sayı olana kadar başlangıcı durdurur.

| Değişken | Varsayılan | Anlamı |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (Docker'da `/data`) | Dosyaların ve durumun tutulduğu yer |
| `KEPT_FAST_DIR` | — | Veritabanı ve küçük resimler için hızlı bir diskte (SSD) bulunan klasör. Dosyalar veri klasöründe kalır. `off` veritabanını ve küçük resimleri veri klasörüne geri taşır (bkz. [Hangi disk](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Adres ve port |
| `KEPT_TRUST_PROXY` | `false` | Ters vekilden gelen `X-Forwarded-*` başlıklarına güvenir |
| `KEPT_PUBLIC_URL` | — | Dış adres, ör. `https://kept.example.com`: çerezler ve geçiş anahtarları için HTTPS sayılır |
| `KEPT_SCAN_INTERVAL` | `auto` | KeptBox dışında yapılan değişiklikleri arar. `auto` ile günde bir kez her yeri, 15 dakikada bir de yalnızca izlenemeyen yerleri tarar (ağ paylaşımlarını her zaman, disk havuzlarını yalnızca biri KeptBox'ı kullanırken). Ya da `12h` gibi bir süre (`0` = asla) |
| `KEPT_WATCH` | `true` | Veri klasöründeki ve eklenen disklerdeki değişiklikleri saniyeler içinde görür |
| `KEPT_PREVIEW_WORKERS` | en fazla 4, CPU sayısı kadar; 4 GB'tan az bellekte CPU'ların yarısı, 2 ile 4 arası | Aynı anda oluşturulan küçük resimler ve arşiv listeleri |
| `KEPT_VERSION_DAYS` | `90` | Eski dosya sürümlerini bu kadar gün saklar (dosya başına en yeni 3 sürüm her zaman saklanır; `0` = sonsuza dek) |
| `KEPT_TRASH_DAYS` | `30` | Çöp kutusundaki öğeleri bu kadar gün sonra siler (`0` = asla) |
| `KEPT_DISKS` | — | Sunucudaki başka klasörler, tek bir hesaba salt okunur gösterilir, ör. `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (bkz. [Diğer diskler](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Web uygulamasında disklerin ve yedek klasörlerinin seçilebileceği yerler |
| `KEPT_BACKUP_TARGETS` | — | Kullanıcıların şifreli yedek gönderebileceği yerler, ör. `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (bkz. [Yedekleme](#backup)) |
| `KEPT_UPDATE_URL` | GitHub'daki sürüm bildirimi | En yeni sürümün günde bir kez sorulduğu yer. `off`: asla. Yöneticiler bunu web uygulamasından da kapatabilir |
| `KEPT_DROPBOX_APP_KEY` | — | Dropbox'tan dosya getirmek için bir Dropbox uygulamasının anahtarı (Ayarlar, Dosyaları getir). Yalnızca anahtar: giriş PKCE ile yapılır ve kişi Dropbox'ın gösterdiği kodu yapıştırır; bu yüzden gizli anahtar ve yönlendirme adresi ayarlanmaz (ADR 0037). `files.content.read` ve `files.metadata.read` izinlerine sahip kapsamlı bir uygulama kaydedin |
| `KEPT_FACES` | Python ve OpenCV olan yerde açık | `off` fotoğraflarda yüz bulmayı kapatır |
| `KEPT_DATABASE` | — | Boş: veri klasöründe SQLite. Ya da `postgres://user:password@host/name` (bkz. [SQLite yerine PostgreSQL](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | açık (Linux, x86-64) | `off`: kendi ffmpeg, Python ya da OpenCV'sini indirmez (bkz. [Yüzler](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | indirilen Python, yoksa `python3` | Yüzleri bulmak için kullanılacak Python |
| `KEPT_FRAMES` | ffmpeg/pdftoppm olan yerde açık | `off` video ve PDF önizleme resimlerini kapatır |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` ya da `json` |

<!-- #endregion settings -->

### SQLite yerine PostgreSQL {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

Varsayılan olan SQLite hiçbir kurulum gerektirmez ve bir aile ya da küçük bir ofis için yeterlidir. PostgreSQL
aynı anda çok sayıda kişi için ya da hâlihazırda kullanıldığı yerler içindir.

**KeptBox kursun.** PostgreSQL kuruluysa kurulum sırasında (ya da daha sonra yönetim sayfasında) PostgreSQL'i
seçin ve "KeptBox kursun" seçeneğini bırakın: hiçbir şey yazmanız gerekmez. KeptBox veritabanını veri
klasöründeki `.kept/postgres` içinde oluşturur, kendisiyle birlikte başlatıp durdurur ve ona yalnızca başka
hiçbir kullanıcının açamayacağı bir klasördeki soket üzerinden ulaşır; ağda hiçbir şey dinlemez. Diğer veritabanı
yedekleriyle birlikte her gün `.kept/backups/` içine kopyalanır. Docker imajında PostgreSQL 17 vardır; başka bir
makinede sistemin paketiyle kurun (Debian ve Ubuntu'da `sudo apt install postgresql`, Fedora'da
`sudo dnf install postgresql-server`), sonra "Yeniden bak" düğmesine basın. KeptBox root olarak çalışmaz,
PostgreSQL de öyle: KeptBox'ı kendi kullanıcısıyla çalıştırın (systemd servisi ve imaj böyle yapar). Mesajları
`.kept/postgres.log` dosyasına gider.

Veritabanı oluşturulduğu PostgreSQL ana sürümünde kalır: daha yeni bir sürüm getiren sistem eskisini yanında
tutar (Debian ve Ubuntu böyle yapar) ya da KeptBox başlangıçta hangi sürüme ihtiyaç duyduğunu söyler.
PostgreSQL programları alışılmadık bir yerdeyse klasörlerini `KEPT_POSTGRES_BIN` belirtir. Veri klasörünü
başka bir makineye kopyalamak için önce sunucuyu durdurun: çalışırken kopyalanan bir veritabanı klasörü yedek
değildir (`.kept/backups/` içindeki günlük kopyalar yedektir).

**Zaten çalışan bir tane.** PostgreSQL hâlihazırda çalışıyor ve yedekleniyorsa ya da veritabanı başka bir
makinede duracaksa KeptBox'a kendisine ait boş bir veritabanı verin (bu makinede yanıt veren bir sunucu varsa
kurulum onu kendiliğinden doldurur):

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Ardından web uygulamasında onu seçin: kurulum ilk hesaptan önce her birinin neye uygun olduğunu belirterek
sorar; KeptBox adresi dener ve `.kept/database` içinde saklar (yalnızca kendi kullanıcısı okuyabilir). Ya da
sunucuyu başlatırken belirtin; o zaman bu geçerli olur ve bir daha sorulmaz:

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

Dosyalar veri klasöründe kalır; PostgreSQL'e yalnızca hesaplar, paylaşımlar ve ayarlar gider. Veri klasörü ile
veritabanı ilk başlatmada birbirine bağlanır: başka bir klasörün veritabanı ya da daha önce biri varken boş bir
veritabanı verilmesi, başlatmayı bir mesajla durdurur (`--new-data` onları yeniden bağlar).

Sonradan ikisi arasında geçiş yapmak için yönetim sayfasında, Sunucu → Veritabanı altında parolanızı kullanın. Sunucu
yeniden başlar, hiçbir istek kabul etmeden her şeyi kopyalar, her tabloyu denetler ve ancak ondan sonra
kopyayla çalışır; bırakılan veritabanı değişmez (SQLite dosyası `.kept/backups/` içine gider). İşlem başarısız
olursa kullanılan veritabanı kalır ve yönetim sayfası nedenini söyler. `KEPT_DATABASE` ayarlanmışsa oradan
değiştirin; ya da sunucu durdurulmuşken (kaynak değişmez; her tablo denetlenir):

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite'tan PostgreSQL'e
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL'den SQLite'a
```

Ardından `KEPT_DATABASE` ile (veya olmadan) başlatın; SQLite için yeni dosyayı `.kept/db.sqlite` konumuna koyun.
Dosyaların içinde arama sonraki başlatmada dosyalardan yeniden okunur. Yükseltme öncesi yedekler, günlük kopya ve
`kept backup` PostgreSQL'de KeptBox'ın kendisinin yazdığı `.keptdump.gz` dosyalarıdır (`pg_dump` gerekmez).

<!-- #endregion postgres -->

### Yüzler ile video ve PDF resimleri {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

Kurmanız gereken bir şey yoktur. x86-64 Linux'ta KeptBox ilk başlatmasında gerekenleri bir kez veri klasörüne
(`.kept/helpers`, yaklaşık 185 MB) indirir: OpenCV ve PDFium içeren kendi Python'u ile ffmpeg. Her dosya
KeptBox içinde kayıtlı bir SHA-256 ile doğrulanır (ADR 0041). O zamana kadar ve ağ yokken diğer her şey normal
çalışır ve saatte bir yeniden dener. Docker imajında bunlar zaten vardır.

Docker olmadan bir Raspberry Pi (arm64) üzerinde hiçbir şey indirmez: sistemin kendi paketlerini kurup KeptBox'ı
yeniden başlatın: `sudo apt install ffmpeg poppler-utils python3-opencv`.

Kurulum yüzlerin nasıl bulunacağını sorar; Yönetim sayfasında *Fotoğraflar ve arama* altında, Android uygulamasında da Yönetim altında aynı seçenek yer alır: *Kapalı*, her türlü kullanım için ücretsiz ve yeni fotoğraflar okunurken yaklaşık 0,5 GB bellek kullanan *Hafif (SFace)* ya da kişileri birbirinden ayırmada daha iyi, yaklaşık 1,2 GB bellek kullanan, indirmek için 174 MB daha büyük ve ağırlıkları yalnızca ticari olmayan kullanıma açık *Daha isabetli (ArcFace)*. Sunucunun belleğine uygun olanı zaten seçilidir: 3 GB altında Kapalı, 8 GB altında Hafif, 8 GB ve üzerinde ArcFace. Bellek, son yeni fotoğraftan 5 dakika sonra geri verilir.

`KEPT_HELPERS=off` hiçbir şey indirmez; o zaman sistemde olanlar kullanılır (`ffmpeg`, `pdftoppm`, daha iyi yüz
bulucu için OpenCV 4.8, metin için 4.10 veya yenisiyle `python3`) ve `KEPT_FACES_PYTHON` başka bir Python gösterebilir.

### Fotoğraflardaki yazılar {#text-in-photos}

Açmadığınız sürece kapalıdır: *Yönetim → Fotoğraflar ve arama*. KeptBox o zaman fotoğraflarda yazılı olanı, fiş, tabela ve ekran
görüntüleri gibi şeyleri okur; böylece arama onları bulur. Sizin sunucunuzda, yüzlerle aynı Python ve OpenCV ile okunur; `KEPT_FACES=off`
ikisini de dışarıda bırakır.

- Bir kez 13 MB indirir; Hugging Face'ten, KeptBox içinde yazılı bir SHA-256 ile doğrulanarak.
- Okurken 0,4 ile 0,7 GB arası bellek kullanır; yüzlerle aynı anda değil, işi bitince geri verir.
- Bir fotoğraf dört çekirdekte yaklaşık bir saniye sürer, yazıyla doluysa daha uzun: büyük bir arşiv saatler, küçük bir makinede günler alır. Bu sırada
  sunucuyu kullananlar önce gelir. Yeni fotoğraflar geldikçe okunur.
- Yalnızca Latin harfleriyle yazılan diller. Kasa ve kilitli klasör hiç okunmaz.
- Yeniden kapatılınca artık bir şey okunmaz; önce okunanlar yine bulunur.

<!-- #endregion faces -->

### Diğer diskler {#other-disks}

<!-- #region disks -->

En kolay yol web uygulamasındadır: *Yönetim → Depolama ve yedekleme → Disk bağla*. `/mnt`, `/media`, `/run/media` ya da
`/srv` altından bir klasör (başkalarını `KEPT_DISK_ROOTS` ile `:` kullanarak ayırıp belirtin), nasıl görüneceğini
(diskin dosyalarının olduğu gibi durduğu tek bir ortak klasör ya da herkese ayrı klasör), kimlerin erişip yalnızca
okuyacağını mı yoksa yazacağını da mı ve yazanlar için bir sınır seçersiniz. Böyle bir disk, üzerine yazılırken
kök dizininde `.keptbox` klasörü tutar: sürmekte olan yüklemeler ve kendi çöp kutusu. Dosyaları gece yedeğine
girmez. Bkz. [ADR 0044](adr/0044-disks-of-their-own.md). Yedek yerleri de aynı şekilde seçilir.

Ana disk de listede: KeptBox’ı çalıştıran kullanıcının ev klasörü (`~`), gizli klasörler hariç. Yeni klasörü de aynı yerde oluşturabilirsin.

KeptBox'ın kendi verilerinin bulunduğu disk de içindekilerle birlikte bütün olarak bağlanabilir. Üzerindeki, verileri tutan klasör dışarıda bırakılır: gösterilmez, yerine hiçbir şey oluşturulamaz, yeniden adlandırılamaz ya da silinemez. Bir yedek yeri yine veri klasörünü içeremez, hiçbir disk de onun içinde olamaz.

#### Bir WebDAV sunucusu ya da bulut, disk olarak {#a-webdav-server-or-a-cloud-as-a-disk}

Disk, sunucudaki bir klasördür. Bir WebDAV sunucusu, başka bir KeptBox ya da [rclone](https://rclone.org)'un bildiği bulutlardan biri, rclone onu oraya bağladığında disk olur. Uzak ucu `rclone config` ile ekledikten sonra, KeptBox'ın çalıştığı kullanıcıyla bir kez:

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Sonra `/mnt/remote` klasörünü *Yönetim → Depolama ve yedekleme* bölümünden bağlayın. Bağlantı yokken klasör boştur; disk bağlı değil görünür ve üzerindeki hiçbir şey silinmiş sayılmaz. Öbür tarafta yapılan değişiklikler saniyeler içinde değil, 15 dakika içinde görülür; büyük klasörler de sunucunun kendi diskindekinden daha yavaş listelenir. Her açılışta bağlanması için aynı `rclone mount` komutunu `--daemon` olmadan, KeptBox'tan önce başlayan bir systemd servisinden çalıştırın.

#### Diskler ve systemd servisi {#disks-and-the-systemd-service}

Servis yalnızca `/srv/kept` dizinine yazabilir. İster veriler, ister bağlı bir disk, ister yedekler için yazması
gereken diğer her diske izin verin: `sudo systemctl edit keptbox` komutunu çalıştırın, diskinizin klasörüyle
bu satırları ekleyin ve servisi yeniden başlatın.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Ayarlardan disk tanımlama {#disks-from-the-settings}

`KEPT_DISKS`, `/mnt/hdd/Photos` gibi başka bir yerde duran bir klasörü tek bir hesabın en üst düzey klasörü
olarak gösterir. Göz atabilir, önizleyebilir, indirebilir ve paylaşabilirsiniz; kotadan sayılmaz. **Orada
tanımlanan bir disk salt okunurdur:** KeptBox orada asla bir değişiklik yapmaz; bu yüzden içine yükleme,
yeniden adlandırma, taşıma ya da silme reddedilir. Başka programların orada yaptığı değişiklikler
saniyeler içinde görünür. İlk tarama özet değerini hesaplamak için her dosyayı okur; büyük bir diskte
bu saatler sürebilir, ancak disk bu sırada kullanılabilir. Disk bağlı değilse klasörü listede kalır ve disk geri
gelene kadar dosyaları açılamaz. Bkz. [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Yedekleme {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS`, kullanıcılara *Ayarlar → Dosyalar → Yedekleme* altında yedekleme yeri sunar: başka bir
diskte bir klasör ya da [rclone](https://rclone.org) üzerinden bir bulut. Disk üzerinde yedek,
`<target>/<username>/files/` içinde sıradan dosyaların düz kopyasıdır; silinen ve değişen dosyalar 30 gün
`.deleted/` içinde tutulur; şifrelemek isteğe bağlıdır. Bulut her zaman şifrelidir.

Bulut için sunucuya rclone kurun (Docker imajında zaten var). Uzak bir konum (burada `mycloud`) eklemek için
KeptBox'ın çalıştığı kullanıcıyla bir kez `rclone config` çalıştırın (Docker ile `docker compose exec kept rclone config`). Ardından
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox` ayarını yapın.

Şifreli bir yedeği, yeni bir makinede bile yalnızca hedef ve parolayla geri yüklemek için:

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Yedekleme yerinde bazı dosyalar bozuk ya da eksik olsa bile diğerleri geri gelir. Geri gelmeyenlerin adları
aynı klasördeki `Not brought back.txt` dosyasında yer alır. Bunu önlemek için KeptBox her yedeklemede bazı dosyaları
oradan tekrar okur ve eksik ya da bozuk olanları yeniden gönderir. Böyle bir durumda Yedekleme penceresinde bilgi verir.

Yedekleme yerinin kabul etmediği dosyalar atlanır ve adları Yedekleme penceresinde görünür. Örneğin FAT32 diske 4 GB'tan büyük dosyalar yazılamaz.
Windows için biçimlendirilmiş bir diske (exFAT, FAT32) düz kopya alırken adında `:` ya da `?` gibi işaretler olan dosyalar atlanır. Şifreli yedekte dosya adı sınırlaması yoktur.

Çöp kutusu, eski sürümler ve paylaşım bağlantıları yedekte yer almaz. Bkz.
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Kaybedilen iki adımlı giriş {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

Hem telefonunu hem de kurtarma kodlarını kaybeden biri için: sunucuda (`--data-dir` ile ya da kapsayıcı içinde)
`kept reset-2fa <username>` çalıştırın.

<!-- #endregion lost-2fa -->

## 8. Sorun giderme {#_8-troubleshooting}

<!-- #region troubleshooting -->

**"verilerin bulunduğu disk salt okunur".** NTFS'te Windows diski kullanımda işaretlemiş olabilir: Hızlı
Başlatma'yı kapatın, Windows'u tamamen kapatın ya da `chkdsk` çalıştırın. ext4 ve diğerlerinde Linux bunu disk
hatalarından sonra yapar: diski `fsck` ile denetleyin.

**"veritabanı hasarlı".** Genellikle elektrik kesintisinden sonra olur. Dosyalarınız sıradan dosyalardır ve
etkilenmez. Mesaj `.kept/backups` içindeki en yeni günlük kopyanın adını verir: onu `.kept/db.sqlite` üzerine
kopyalayın ve yanındaki `-wal` ile `-shm` dosyalarını silin. Yedi günlük kopya saklanır.
Her şey o günkü haline döner. O günden sonra kapatılan cihaz oturumları, silinen bağlantılar ve uygulama
parolaları yeniden geçerli olur. Parolanızı değiştirdiyseniz eski parolanız da yeniden geçerli olur. Bunları gözden geçirin.

**Disk tamamen dolu.** Yine de giriş yapabilirsiniz: KeptBox bunun için 80 MB ayırır ve disk dolduğunda bu
alanı bırakır. Dosyaları silip çöp kutusunu boşalttığınızda bu alan yeniden ayrılır.

- **"Geçiş anahtarları için sunucunun HTTPS üzerinden alan adıyla açılması gerekir"**: bir IP adresi ya da
  düz HTTP kullanıyorsunuz. [Dışarıdan erişim](#3-reaching-it-from-outside) altındaki yollardan birini kullanın.
- **Ters vekil arkasında giriş yaptıktan hemen sonra çıkış yapılıyor**: vekil sunucu HTTPS diyor ama tarayıcı
  HTTP kullanıyor (ya da tam tersi). `KEPT_PUBLIC_URL` ayarını ve vekil sunucunun `X-Forwarded-Proto`
  gönderdiğini kontrol edin.
- **Sunucu yeniden kurulduktan sonra Android uygulaması Çevrimdışı diyor**: artık bu başka bir sunucudur ve uygulama
  tanımadığı bir ev adresine hiçbir şey göndermez. *Ayarlar*'dan çıkış yap ve yeniden giriş yap.
- **nginx arkasında yüklemeler 1 MB'ta duruyor**: `client_max_body_size 0` eksiktir.
- **nginx arkasında anlık güncellemeler gelmiyor**: `proxy_buffering off` eksiktir.
- **Günlükte "cannot watch every folder"**: çok büyük klasör ağaçları Linux'un izlenen klasör sınırına takılır.
  Sınırı yükseltin (`sudo sysctl fs.inotify.max_user_watches=1048576`); o zamana kadar KeptBox oradaki
  değişiklikleri 15 dakikada bir kontrol eder.
- **Günlükte "withholding removals"**: bir anda çok sayıda dosya ortadan kayboldu ve KeptBox diskin bağlı
  olmama ihtimaline karşı onları unutmayı reddetti. Gerçekten siz sildiyseniz, depolama geri geldikten sonraki
  tarama bunu onaylar. Bkz. [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **"KeptBox'ın sunucu diskinde bunun için izni yok"**: dosya ya da klasör sunucudaki başka bir kullanıcıya
  aittir. Bu durum, oraya başka bir program (çoğu zaman root olarak çalışan bir konteyner, örneğin bir müzik
  indirici) dosya koyduğunda olur. Sahipliğini KeptBox'ın çalıştığı kullanıcıya verin; `KEPT_UID` farklı
  ayarlanmadıysa Docker'da bu uid 1000'dir: `sudo chown -R 1000:1000 /path/to/the/folder`. Sorunun tekrar
  etmemesi için o konteyneri de aynı kullanıcıyla çalıştırın (compose dosyasında `user: "1000:1000"` ya da
  `PUID` ve `PGID` ile).
- **Hiç durmayan sabit disk**: kimse kullanmazken KeptBox günde bir kez her şeye göz atmak dışında
  diskleri rahat bırakır. `KEPT_SCAN_INTERVAL` kısa bir süreye ayarlandıysa kaldırın. Disk havuzları (Unraid paylaşımları, mergerfs)
  nelerin değiştiğini bildirmez. Bu yüzden KeptBox bunları yalnızca biri KeptBox'ı kullanırken 15 dakikada bir tarar.
  Tüm değişiklikler havuz ya da KeptBox üzerinden yapılıyorsa `KEPT_SCAN_INTERVAL=24h` yeterlidir. Diskin ne zaman uyuyacağını
  sistemden, örneğin `hdparm -S` ile ayarlayabilirsiniz. Yedekleme ya da başka bir program diski uyanık tutabilir.
- **KeptBox her açıldığında sabit disk uyanıyor**: veritabanı bu disktedir. Bilgisayarınızda SSD varsa veritabanını oraya taşıyın
  (`KEPT_FAST_DIR`, bkz. [Hangi disk](#which-disk)).
- **"Sunucunun disk alanı bitiyor"**: veritabanına her zaman yazılabilmesi için 512 MB'tan az boş alan
  kalacaksa yüklemeler reddedilir.
- Günlüğü `docker compose logs -f` veya `journalctl -u keptbox -f` ile görebilirsiniz.

<!-- #endregion troubleshooting -->
