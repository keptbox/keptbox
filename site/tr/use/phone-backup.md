# Telefon yedekleme

Android uygulaması fotoğraflarınızı, videolarınızı ve seçtiğiniz klasörleri, uygulama kapalıyken bile sunucunuza gönderir.

<Shot phone name="phone-backup" alt="Uygulamanın Yedekleme sayfası" />

## Yedeklemeyi açma {#turn-it-on}

1. Uygulamada *Ayarlar → Yedekleme* bölümünü aç, **Fotoğraf ve videolar** seçeneğine dokun ve **Yeni fotoğrafları yedekle** ayarını aç.
2. **Fotoğraf albümleri** altında telefondaki hangi albümlerin gideceğini seçin. Bunlar KeptBox'ta da albüm olarak oluşturulabilir. Boş olanlar, **Boş albümleri de oluştur** seçeneğini açmadığınız sürece atlanır.
3. Uygulama sorduğunda **arka planda çalışmasına** izin verin. Birçok telefon pil tasarrufu için uygulamaları durdurur; o zaman
   yedekleme yalnızca uygulama açıkken çalışır.

Fotoğraflar çektikten kısa süre sonra gönderilir ve Wi-Fi bekler. **Mobil veride de** açıkken Wi-Fi olmadan da gider; o zaman videoların
kendi anahtarı olur.

Uygulama her seferinde albümlerinizi tek tek dolaşmaz: telefona neyin yeni olduğunu sorar ve yalnızca onu gönderir. Yeni bir şey yoksa uygulamayı açmak hiçbir şey başlatmaz. Haftada bir, telefon şarjdayken hiçbir fotoğrafın atlanmadığından emin olmak için bütün fotoğraflara bakar.

Telefonda düzenlediğiniz bir fotoğraf yeniden gönderilir. Önce gönderilen kopya da sunucunuzda kalır.

**Fotoğraf albümleri** her albümün ne kadarının yedeklendiğini de belirtir. Oradaki **Tümünü tekrar kontrol et**, her fotoğrafı sunucunuzda arar ve eksik olanı ve orada sildiklerinizi de gönderir.

## Diğer klasörler {#other-folders}

Yedekleme sayfasındaki **Klasör ekle**, WhatsApp resimlerinin bulunduğu klasör gibi telefondaki herhangi bir klasörü alır. Her klasörün
kendi kartı ve arkasında kendi seçenekleri vardır: nereye gideceği (**Dosyalarım** veya [kasa](/use/vault)), ne zaman, mobil veride de
olup olmayacağı ve kaç eski kopyanın saklanacağı.

Bir albüm veya klasör, sunucunuzdaki birinin sizinle paylaştığı bir klasöre de gidebilir: nereye gideceğine dokunun ve **Benimle paylaşılanlar** seçeneğini seçin. Artık sizinle paylaşılmıyorsa o kısım bekler ve bunu bildirir.

## Hepsi için {#for-all-of-them}

Bunlar Yedekleme sayfasında, klasörlerin altındadır ve fotoğraflar ile klasörler için birlikte geçerlidir:

- **Aylık mobil veri sınırı**: yedeklemenin mobil veri üzerinden ne kadar veri gönderebileceği. Bu sınırı aşacak bir dosya başlatılmaz ve
  Wi-Fi bekler. Bir miktar seç ya da MB veya GB olarak kendin yaz.
- **Yalnızca şarjdayken**: her şey şarj aletini bekler.
- **Pil**: %15 veya altındayken ya da telefonun pil tasarrufu açıkken yedekleme ara verir ve daha sonra kendiliğinden devam eder.
  Şarjdayken ya da kendiniz başlattığınızda yine de çalışır.
- **Gece yedeği**: ilk büyük yedekleme için. Ekran kararır ve açık kalır, birkaç dosya birden gönderilir, sabah da neyin gittiğini neyin gitmediğini söyler. Telefonu şarj aletine koyun.
- **Haftalık özet**, **Hız ve bildirimler** altında: haftada bir, bir bildirim neyin yedeklendiğini ve neyin yedeklenmediğini belirtir.

Klasörlerinin altındaki **Her şeyi şimdi yedekle** zamanını beklemez. Sayfanın en altındaki **Son gönderilenler**,
en son nelerin gönderildiğini listeler.

## Yer aç {#free-up-space}

**Yer aç**, hem telefonda hem de sunucunuzda bulunan dosyaları en büyükten küçüğe gösterir. Gidecek olanları seçip çöp kutusuna dokunun:
yerin açılması için telefondan hemen ve kalıcı olarak silinir, sunucunuzda ise kalır.
Liste, uygulamanın her dosyayı gönderdiğinde not aldıklarına göre hazırlanır; bu yüzden beklemeden açılır. Silme işlemi bu nota güvenmez:
sunucu her dosya silinmeden hemen önce kendi kopyasını okuyup telefondakiyle bayt bayt karşılaştırır. Aynı olmayanlar telefonda kalır ve
sunucuya ulaşılamıyorsa hiçbir şey silinmez.

Sunucuya başka bir yoldan ulaşan fotoğraflar, örneğin bilgisayardan kopyalananlar, henüz listede değildir. Altındaki **Onları ara** düğmesi bunları bulur.

::: warning
Bundan sonra tek kopya sunucunuzda kalır. Önce bir [sunucu yedeğiniz](/run/backups) olduğundan emin olun.
:::

## Yedekleme çalışmıyorsa {#if-it-does-not-run}

- **Beklemede mi?** Yedekleme sayfası ve (Ayarlar'daki) **İşler** neyi ve kaç dosyanın beklediğini söyler: Wi-Fi, şarj aleti, pil, telefonun soğuması ya da sizin düzeltmeniz gereken bir şey, örneğin diski dolu bir sunucu.
- **Telefon mu durduruyor?** Telefonun kendi ayarlarından KeptBox'ın pil ayarlarını bulun ve arka planda sınırsız çalışmasına
  izin verin.
- *Ayarlar → Günlükler*, neyin ne zaman yapıldığını gösterir.
