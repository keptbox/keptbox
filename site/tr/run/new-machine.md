# Başka bir makineye taşınma

KeptBox'ın bildiği her şey veri klasöründedir: dosyalar, hesaplar, paylaşımlar, sürümler ve ayarlar. Klasörü yanınıza aldığınızda yeni makine eskisinin aynısı olur.

::: tip Yalnızca başka bir disk mi?
Aynı makinede bunu sizin yerinize `kept move` yapar ve her baytı denetler: [Hangi disk](/start/disk).
:::

## 1. Eski sunucuyu durdurun {#_1-stop-the-old-server}

Çalışan bir sunucunun klasörünü asla kopyalamayın: veritabanı yarım yazılmış hâlde kopyalanabilir.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Veri klasörünü kopyalayın {#_2-copy-the-data-folder}

Bu klasör Docker'da `./data`, systemd servisinde ise `/srv/kept` konumundadır. İçinde `location` adlı bir dosya varsa verileriniz başka bir diske taşınmış demektir: o dosya yeni konumu yazar ve kopyalamanız gereken klasör odur.

Yeni makinede, adresteki yerlere kendi bilgilerinizi yazarak çalıştırın:

::: code-group

```sh [Docker]
mkdir keptbox && cd keptbox
rsync -aH --info=progress2 you@old-server:keptbox/data/ ./data/
rsync you@old-server:keptbox/compose.yml .
```

```sh [systemd]
sudo rsync -aH --info=progress2 you@old-server:/srv/kept/ /srv/kept/
sudo chown -R kept:kept /srv/kept
```

:::

İki klasörün de sonundaki `/` işaretine dikkat edin. systemd kullanıyorsanız bu adımdan önce yeni makineye [KeptBox'ı kurun](/start/linux) ve yeniden durdurun. Eski makinede oturum açtığınız hesabın bu klasörü okuma izni olmalıdır.

## 3. Yeni sunucuyu başlatın {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Aynı ya da daha yeni bir KeptBox sürümü kullanın. Eskisi gibi, aynı parolayla giriş yapın.

## 4. Her şeyi yeni sunucuya yönlendirin {#_4-point-everything-to-it}

- Adres değiştiyse `KEPT_PUBLIC_URL` ayarını [yeni adrese](/start/outside) göre güncelleyin ve uygulamada *Ayarlar* sayfasının üstünden adresi değiştirin.
  Yeni adresten tekrar giriş de yapabilirsiniz. Aynı hesabı kullanırsanız telefon dosyalarını saklar ve her şeyi baştan göndermez.
- Geçiş anahtarları bir sunucu adına bağlıdır. Bu ad değiştiyse parolanızla giriş yapıp geçiş anahtarlarını yeniden ekleyin.
- Daha önce paylaştığınız bağlantılar yalnızca adres aynı kalırsa çalışır.

Yeni makinede birkaç dosya ve fotoğraf açıp kontrol edene kadar eski klasörü saklayın.

::: warning Her seferinde tek biri
İkisini birden kullanmaya devam etmeyin. Birbirlerinden haberleri yoktur; birine eklediğiniz şey diğerinde olmaz.
:::
