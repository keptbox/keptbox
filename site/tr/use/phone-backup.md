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

**Hangi fotoğraflar gitsin**: tümü, bugünden itibaren çektikleriniz ya da seçtiğiniz bir tarihten sonrakiler. Daha eskiler yalnızca telefonda kalır. Kendi elinizle gönderdiğiniz bir fotoğraf ne kadar eski olursa olsun her zaman gider.

**Sunucudaki klasörler**: her şey *Photos* gibi tek bir ana klasöre gider. İçinde her albüme ayrı klasör olabilir ya da olmayabilir; ayrıca
yıl, ay veya güne göre klasörler oluşturabilirsiniz. Hangisinin önce geleceğini de seçersiniz: *Photos/Camera/2026* ya da *Photos/2026/Camera*.
Sayfa nasıl görüneceğini gösterir. Bir albümün yine başka bir yerde kendi klasörü olabilir.

Daha sonra değiştirirseniz uygulama, sunucunuzda zaten bulunan fotoğrafların da taşınıp taşınmayacağını sorar ve klasörleri
olacakları hâliyle, her birinde kaç fotoğraf olacağını da belirterek gösterir. Hiçbir şey silinmez ya da yeniden gönderilmez;
albümlerinizde ve favorilerinizde olanlar orada kalır. Hayır derseniz bunu daha sonra aynı sayfadan yine yapabilirsiniz.

Bu, Immich'ten gelen fotoğraflar için de geçerlidir. Bir fotoğrafın hangi albüme ait olduğu, fotoğraf telefonunuzda varsa telefonun
söylediği, yoksa KeptBox'ta içinde bulunduğu albümdür. Hiçbir albümde olmayan bir fotoğraf yılının klasöründe kalır ve uygulama
bunların kaç tane olduğunu söyler.

**Fotoğraf albümleri** her albümün ne kadarının yedeklendiğini de belirtir. Oradaki **Tümünü tekrar kontrol et**, her fotoğrafı sunucunuzda arar ve eksik olanı ve orada sildiklerinizi de gönderir.

## Diğer klasörler {#other-folders}

Yedekleme sayfasındaki **Klasör ekle**, WhatsApp resimlerinin bulunduğu klasör gibi telefondaki herhangi bir klasörü alır. Her klasörün
kendi kartı ve arkasında kendi seçenekleri vardır: nereye gideceği (**Dosyalarım** veya [kasa](/use/vault)), ne zaman, mobil veride de
olup olmayacağı ve kaç eski kopyanın saklanacağı.

**Neler gider** size bağlı. Yeni bir klasör siz sayfasından çıkana kadar bekler, böylece seçmek için zamanınız olur:

- **Hangi tarihten itibaren**: son değişikliği bu tarihten önce olan dosyalar yalnızca telefonda kalır.
- **Alt klasörler**: telefonda kalmasını istediklerinizi kapatın; örneğin *Download/Telegram* olmadan *Download*. Yeni bir alt klasör siz kapatana kadar gider.
- **Hariç tutulanlar**: gizli dosyalar, dosya türleri, addaki sözcükler ve belirli bir boyuttan büyük ya da küçük dosyalar.

Bir şeyi hariç tutmak, sunucunuzda zaten bulunanları asla silmez.

**Başka saat**, bir klasöre ikinci bir saat ya da daha fazlasını verir: hafta içi 23:00 ve hafta sonu 10:00 gibi.

**Nelerin gideceğini gör**, klasöre bakar ve hiçbir şeyi değiştirmez. Kaç dosyanın gideceğini ve bunun ne kadar yer tutacağını,
hangi alt klasörlerden geleceğini ve geri kalanların neden kalacağını söyler.

**Baştan karşılaştır**, sunucunuzda bir şey eksik göründüğünde içindir. Her dosya orada aranır ve eksik olan yeniden gönderilir;
orada sildikleriniz de. Orada zaten bulunanlar iki kez gönderilmez.

Kasaya yedeklenen klasörlerde de aynı kural geçerlidir. Kasadan sildikleriniz kendiliğinden geri gelmez. **Baştan karşılaştır** düğmesine
dokunursanız yeniden gönderilir. Kasayı tamamen boşaltırsanız her şey yeniden gönderilir.

### Gönderdikten sonra telefondan kaldırma {#remove-from-the-phone-after-sending}

Ekran kayıtları, ses kayıtları ya da indirilenler için bir klasör kendi kendini boşaltabilir: **Gönderdikten sonra sil**, bir gün,
bir hafta ya da belirlediğiniz bir süre sonra. Siz açana kadar kapalıdır ve Android o klasör için sizden izin ister.

Bir dosya silinmeden önce sunucunuz kendi kopyasını yeniden okur ve telefondakiyle karşılaştırır. Yalnızca birebir aynı olan ve
yakın zamanda ne değiştirilen ne de gönderilenler telefondan silinir. Bundan sonra tek kopya sunucunuzda olur; bu yüzden
[sunucuyu da yedekleyin](/run/backups). Daha sonra yeni bir dosya silinenle aynı adı taşırsa onun yerine değil, yanına
*Recording 1 (2)* olarak konur.

Kasaya ya da birinin sizinle paylaştığı bir klasöre giden bir klasör için bunu açamazsınız.

### Yeni bir telefon {#a-new-phone}

Sunucunuz bu klasörlerin ayarlarını saklar. Yeni bir telefonda ya da uygulamayı yeniden kurduğunuzda Yedekleme sayfası bunları
eskisi gibi kurmayı önerir. Android hiçbir uygulamayı kendiliğinden bir klasöre sokmadığı için her birini bir kez açarsınız;
uygulama doğru yerden başlar. Bu seçenek **Klasör ekle** altında da bulunur. Kasaya giden klasörler bunların arasında değildir:
sunucuya onlar hakkında hiçbir şey söylenmez.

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

- **Hızlı Ayarlar'da düğme**, **Hız ve bildirimler** altında: ekranı aşağı çektiğinizde Wi-Fi'ın yanında *Şimdi yedekle*. Uygulamayı açmadan başlar.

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

## Sunucuyu yedekten geri yükledikten sonra {#after-the-server-was-put-back-from-a-backup}

Uygulama, sunucunuzun telefonun son gönderdiği verilerden daha eski bir hâle döndüğünü ya da aynı adreste yeniden kurulduğunu fark eder.
Eksikleri kendiliğinden yeniden gönderir ve albümlere de ekler. Sunucuda sildiğiniz fotoğraflar silinmiş olarak kalır. Bir klasörün tamamını
yedekliyorsanız uygulama sildikleriniz de dahil olmak üzere sunucuda eksik olan her şeyi yeniden gönderir.

**Çevrimdışı tut** ile telefonda tuttuğunuz dosyalar artık sunucuda olmasa bile telefonda kalır. **Bu telefonda** sayfasında bu dosyaların
her birinin artık sunucuda olmadığı belirtilir. Uygulama dosyayı silmeden önce size sorar. **Şuraya yükle…** ile dosyayı sunucuya geri yükleyebilirsiniz. Sunucuya bir daha
erişemeyecekseniz çıkış yapmadan önce dosyaları bu sayfadan kaydedin. Çıkış yaptığınızda telefonda tutulan kopyalar silinir. Uygulama önce size sorar.

## Yedekleme çalışmıyorsa {#if-it-does-not-run}

- **Beklemede mi?** Yedekleme sayfası ve (Ayarlar'daki) **İşler** neyi ve kaç dosyanın beklediğini söyler: Wi-Fi, şarj aleti, pil, telefonun soğuması ya da sizin düzeltmeniz gereken bir şey, örneğin diski dolu bir sunucu.
- **Telefon mu durduruyor?** Telefonun kendi ayarlarından KeptBox'ın pil ayarlarını bulun ve arka planda sınırsız çalışmasına
  izin verin.
- *Ayarlar → Günlükler*, neyin ne zaman yapıldığını gösterir.
