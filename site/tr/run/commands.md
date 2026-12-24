# Tüm komutlar

KeptBox tek bir programdır: `kept`. Sunucuyu başlatan `serve` dışında komutlara nadiren ihtiyacınız olur. Gerisi sunucunun bakımı içindir.

::: tip Nerede çalıştırılır
**Docker** kullanıyorsanız komutları `compose.yml` dosyasının bulunduğu klasörde çalıştırın. **systemd** kullanıyorsanız `kept` kullanıcısı olarak çalıştırın ve veri klasörünü `--data-dir` ile belirtin. Her komut `-h` ile neler yapabildiğini gösterir; örneğin `kept move -h`.
:::

| Komut | Ne yapar | Sunucu |
|---|---|---|
| [`kept serve`](#start-the-server) | Sunucuyu başlatır | |
| [`kept backup`](#copy-the-database) | Veritabanını kopyalar | Çalışabilir |
| [`kept restore`](#bring-back-an-encrypted-backup) | Şifreli bir yedekten dosyaları geri getirir | Gerekmez |
| [`kept move`](#move-the-data-to-another-disk) | Verileri başka bir diske taşır | Durdurulmuş |
| [`kept database copy`](#change-the-database) | SQLite ile PostgreSQL arasında kopyalar | Durdurulmuş |
| [`kept update`](#update-and-go-back) | Yeni sürüm kurar ya da eskiye döner | Çalışabilir; geri dönmek için durdurulmuş |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Bir kişi için iki adımlı girişi kapatır | Çalışabilir |
| [`kept version`](#which-version) | Hangi sürümün kurulu olduğunu söyler | Çalışabilir |

## Sunucuyu başlatın {#start-the-server}

Bunu sizin yerinize servis veya kapsayıcı yapar. Bir şey denemek için elle çalıştırmak isterseniz:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Tüm seçenekleri aynı zamanda birer [ayardır](/run/settings).

## Veritabanını kopyalayın {#copy-the-database}

Sunucu çalışırken de güvenlidir. Kopyanın nereye kaydedildiğini yazdırır.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Bu yalnızca veritabanıdır, dosyalarınız buna dahil değildir: bkz. [Yedekler](/run/backups).

## Şifreli bir yedeği geri getirin {#bring-back-an-encrypted-backup}

Yalnızca yedek ve parolası yeterlidir; KeptBox hiç kurulmamış bir makinede de çalışır. Geri yüklenecek klasör boş olmalıdır.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Verileri başka bir diske taşıyın {#move-the-data-to-another-disk}

Yeterli alan olup olmadığını denetler, kopyalar, her baytı karşılaştırır ve ancak o zaman yeni diske geçer. Eski kopya siz silene kadar yerinde kalır.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

Her şey sorunsuz çalıştığında eski kopyayı silin:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Disk başka bir yoldan geri geldiyse klasör yerine `--found /new/path/keptbox` kullanarak verilerin şimdi nerede olduğunu belirtin. Ayrıntılar için bkz. [Hangi disk](/start/disk).

## Veritabanını değiştirin {#change-the-database}

Kolay yolu web uygulamasında *Yönetim → Sunucu → Veritabanı* sayfasıdır. Sunucu durdurulmuşken elle yapmak için:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

Kopyaladığınız kaynak veritabanı değişmez. Geri dönüş yolu dahil tüm ayrıntılar [PostgreSQL](/run/database) sayfasındadır.

## Güncelleme ve geri dönme {#update-and-go-back}

Docker'da güncellenen imajdır:

```sh
docker compose pull && docker compose up -d
```

Docker olmadan:

```sh
sudo kept update --check    # yalnızca daha yeni bir sürüm olup olmadığını söyler
sudo kept update
sudo systemctl restart keptbox
```

Bir önceki sürüme dönmek için bkz. [Güncellemeler ve geri dönme](/run/updates).

## Giriş yapamayan birine yardım edin {#help-someone-who-cannot-sign-in}

Telefonunu ve kurtarma kodlarını kaybeden bir kişi için:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Hangi sürüm {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Günlüğe bakın {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
