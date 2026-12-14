---
layout: home
title: Dosyalarınız ve fotoğraflarınız kendi sunucunuzda
titleTemplate: KeptBox
description: "KeptBox ücretsiz ve açık kaynaktır: dosyalarınızı ve fotoğraflarınızı kendi sunucunuzda tutar. Web uygulaması ve fotoğraf yedekleyen bir Android uygulaması vardır. Dosya ve fotoğraf için bir Nextcloud alternatifidir."
home:
  badge: Ücretsiz ve açık kaynak
  title: Dosyalarınız,
  accent: evinizde.
  lead: Bütün dosyalarınız ve fotoğraflarınız size ait küçük bir sunucuda. Web'de, telefonunuzda, yalnız sizin seçtiğiniz kişilerle.
  actions:
    - icon: download
      text: Başlayın
      link: /tr/start/docker
    - icon: smartphone
      text: Android uygulaması
      link: /tr/download
    - icon: sparkles
      text: Yapay zekâ ile kurun
      link: /tr/start/ai
  webAlt: Web uygulamasının Dosyalarım sayfası
  phoneAlt: Android uygulamasının ana sayfası
  facts:
    - icon: scale
      text: Açık kaynak, hep ücretsiz
    - icon: eye-off
      text: Reklam yok, izleme yok
    - icon: folder
      text: Diskinizde sıradan dosyalar
    - icon: cpu
      text: Raspberry Pi'da bile çalışır
  featuresTitle: Her şey tek bir yerde, o yer de sizin
  features:
    - icon: camera
      title: Fotoğraflar çektiğiniz anda güvende
      text: Android uygulaması kamerayı ve seçtiğiniz klasörleri, kapalıyken bile yedekler.
      link: /tr/use/phone-backup
    - icon: image
      title: Aradığınız fotoğraf elinizin altında
      text: Güne göre, haritada, albümlerde ve içindeki kişilere göre.
      link: /tr/use/photos
    - icon: undo-2
      title: Hatalar geri alınır
      text: Çöp kutusu, eski sürümler ve bütün bir klasörü eski hâline getiren Geri sar.
      link: /tr/use/undo
    - icon: users
      title: Bütün aile için
      text: Herkese ayrı hesap, paylaşılan klasörler ve albümler, diğerleri için bağlantılar.
      link: /tr/use/sharing
    - icon: lock
      title: Özel dosyalar için kasa
      text: Gönderilmeden önce cihazınızda şifrelenir. Sunucunuz bile okuyamaz.
      link: /tr/use/vault
    - icon: hard-drive
      title: İstediğiniz an ayrılın
      text: Her dosya sıradan bir klasörde sıradan bir dosyadır. KeptBox'ı bıraksanız da hepsi yerinde kalır.
      link: /tr/about/leaving
  film:
    title: 72 saniyede KeptBox
    text: Ekranlar gerçek, aile uydurma.
    play: Filmi izleyin
  screensTitle: İçeriye bir göz atın
  android:
    title: Telefonunuzda, her uygulama gibi
    text: Bütün arşiviniz cebinizde. Yeni fotoğraflar eve sizden önce varır.
    points:
      - Kamerayı, WhatsApp'ı ve istediğiniz klasörleri arka planda yedekler
      - Seçtiğiniz dosyaları bağlantı yokken de açılsın diye telefonda tutar
      - İsterseniz parmak izinizle açılır
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Android için indirin
    how: Nasıl kurulur
    link: /tr/start/android
    scan: "Bilgisayarda mısınız? Bunu telefonunuzla okutun."
    photosAlt: Android uygulamasında Fotoğraflar
    backupAlt: Uygulamanın Yedekleme sayfası
  install:
    title: Birkaç dakikada çalışır
    text: "Tek program; web uygulaması ve veritabanı içinde. Docker ile hepsi bu kadar:"
    copy: Kopyala
    ways:
      - icon: container
        title: Docker
        text: En kolay yol, her Linux sunucuda.
        link: /tr/start/docker
      - icon: terminal
        title: Linux ve Raspberry Pi
        text: Docker olmadan, tek dosya ve bir servis.
        link: /tr/start/linux
      - icon: server
        title: CasaOS ve benzerleri
        text: Ev sunucunuzun uygulama sayfasından.
        link: /tr/start/home-server
      - icon: sparkles
        title: Yapay zekâ yanınızda
        text: Sorar, anlatır, adım adım yol gösterir.
        link: /tr/start/ai
  trust:
    title: Sizin için önemli olana göre yapıldı
    text: Kıdemli bir yazılım mühendisi ve bir yapay zekâ, ekip olarak. KeptBox her gün gerçek bir ev sunucusunda ve gerçek telefonlarda kullanılıyor; yaptığı her şey açık, okuyup denetleyebilirsiniz.
    numbers:
      - number: "1.600+"
        text: otomatik test her değişiklikten önce geçer
      - number: "2"
        text: kez çalışır sunucunun bütün testleri, SQLite ve PostgreSQL ile
      - number: "50+"
        text: karar, gerekçesiyle yazılı
      - number: "0"
        text: reklam, izleyici ve bizde açılan hesap
  feedback:
    title: Bir sorun mu var, bir şey mi eksik?
    text: Bize yazın. KeptBox her bildirimle daha iyi oluyor; yazmak için teknik bilgi gerekmez.
    actions:
      - icon: bug
        text: Sorun bildirin
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Fikir önerin
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: Sırada ne var?
        link: /tr/about/roadmap
  support:
    title: Herkese ücretsiz, sevenlerin desteğiyle
    text: Reklam yok, yatırımcı yok. KeptBox işinize yarıyorsa devam etmesine yardım edin. Bir yıldız ya da güzel bir söz de değerli.
    actions:
      - icon: heart
        text: KeptBox'ı destekleyin
        link: /tr/about/support
      - icon: share-2
        text: Arkadaşınıza anlatın
        link: /tr/about/support#share-it
gallery:
  - name: my-files
    text: Dosyalarım
  - name: document
    text: Tarayıcıda açılmış bir Word belgesi
  - name: phone-files
    text: Telefonda dosyalarım
    phone: true
  - name: photos
    text: Çekildikleri güne göre bütün fotoğraflar
  - name: map
    text: Haritada fotoğraflar
  - name: share
    text: Bağlantıyla veya kişilerle paylaşım
  - name: phone-map
    text: Telefonda harita
    phone: true
  - name: rewind
    text: "Geri sar: dosyalarınızın o günkü hâli"
  - name: search
    text: Arama, belgelerin içinde de
  - name: vault
    text: Sunucunun okuyamadığı kasa
  - name: administration
    text: Kişiler, diskler ve yedekler
---
