# Telefon yedekleme

Android uygulaması fotoğraflarınızı, videolarınızı ve seçtiğiniz klasörleri, uygulama kapalıyken bile sunucunuza gönderir.

<Shot phone name="phone-backup" alt="Uygulamanın Yedekleme sayfası" />

## Yedeklemeyi açma {#turn-it-on}

1. Uygulamada *Ayarlar → Yedekleme* bölümünü aç, **Fotoğraf ve videolar** seçeneğine dokun ve **Yeni fotoğrafları yedekle** ayarını aç.
2. **Fotoğraf albümleri** altında telefondaki hangi albümlerin gideceğini seçin. Bunlar KeptBox'ta da albüm olarak oluşturulabilir.
3. Uygulama sorduğunda **arka planda çalışmasına** izin verin. Birçok telefon pil tasarrufu için uygulamaları durdurur; o zaman
   yedekleme yalnızca uygulama açıkken çalışır.

Fotoğraflar çektikten kısa süre sonra gönderilir ve Wi-Fi bekler. **Mobil veride de** açıkken Wi-Fi olmadan da gider; o zaman videoların
kendi anahtarı olur.

## Diğer klasörler {#other-folders}

Yedekleme sayfasındaki **Klasör ekle**, WhatsApp resimlerinin bulunduğu klasör gibi telefondaki herhangi bir klasörü alır. Her klasörün
kendi kartı ve arkasında kendi seçenekleri vardır: nereye gideceği (**Dosyalarım** veya [kasa](/use/vault)), ne zaman, mobil veride de
olup olmayacağı ve kaç eski kopyanın saklanacağı.

## Hepsi için {#for-all-of-them}

Bunlar Yedekleme sayfasında, klasörlerin altındadır ve fotoğraflar ile klasörler için birlikte geçerlidir:

- **Aylık mobil veri sınırı**: yedeklemenin mobil veri üzerinden ne kadar veri gönderebileceği. Bu sınırı aşacak bir dosya başlatılmaz ve
  Wi-Fi bekler. Bir miktar seç ya da MB veya GB olarak kendin yaz.
- **Yalnızca şarjdayken**: her şey şarj aletini bekler.

Klasörlerinin altındaki **Her şeyi şimdi yedekle** zamanını beklemez. Sayfanın en altındaki **Son gönderilenler**,
en son nelerin gönderildiğini listeler.

## Yer aç {#free-up-space}

**Yer aç**, hem telefonda hem de sunucunuzda bulunan dosyaları listeler ve onaylarsanız bunları telefondan siler.
Yalnızca dosya adlarına bakmaz: sunucu kendi kopyasını okuyup telefondakiyle bayt bayt karşılaştırır; önce listelerken,
sonra da silmeden hemen önce. Sunucuya ulaşılamıyorsa hiçbir şey silinmez.

::: warning
Bundan sonra tek kopya sunucunuzda kalır. Önce bir [sunucu yedeğiniz](/run/backups) olduğundan emin olun.
:::

## Yedekleme çalışmıyorsa {#if-it-does-not-run}

- **Beklemede mi?** Yedekleme sayfası neyi beklediğini gösterir: Wi-Fi, şarj aleti veya telefonun soğuması.
- **Telefon mu durduruyor?** Telefonun kendi ayarlarından KeptBox'ın pil ayarlarını bulun ve arka planda sınırsız çalışmasına
  izin verin.
- *Ayarlar → Günlükler*, neyin ne zaman yapıldığını gösterir.
