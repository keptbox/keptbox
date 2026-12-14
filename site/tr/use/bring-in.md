# Dosyaları getirme

*Ayarlar → Dosyalar → Dosyaları getir* bölümünden KeptBox, dosyalarınızı şu an bulundukları yerden alır. Her şey Dosyalarım
içinde yeni bir klasöre gelir ve geldiği yerde hiçbir şey değişmez. İşlem arka planda sürer, bu yüzden sayfayı kapatabilirsiniz.

<Shot name="bring-in" alt="Dosyaları getir: dosyaların nerede olduğunu seçin" />

## Nextcloud, ownCloud veya NAS'tan {#from-nextcloud-owncloud-or-a-nas}

Kendi ayarlarında göründüğü şekliyle WebDAV adresini, kullanıcı adınız ve parolanızla birlikte girin. Bu bilgiler yalnızca bu
aktarım için kullanılır ve saklanmaz.

## Google'dan {#from-google}

1. [takeout.google.com](https://takeout.google.com) adresinde Drive ve Google Fotoğraflar'ı `.zip` dosyaları olarak seçin.
2. Google zip dosyalarını hazırladığında bunları indirip Dosyalarım'a yükleyin.
3. *Dosyaları getir* bölümünden birini seçin. Fotoğraflar çekildikleri tarihi korur.

## Immich'ten {#from-immich}

Immich'i açtığın adresi ve bir API anahtarını gir: Immich'te *Account settings → API keys → New API key* altında. Anahtarın öğeleri, albümleri ve kullanıcıyı okuma ile öğeleri indirme izni olmalı; yalnızca bu aktarım için kullanılır ve saklanmaz. Immich, KeptBox ile aynı sunucuda çalışıyorsa `localhost` yerine ağ adresini kullan (`http://192.168.1.20:2283` gibi).

Fotoğraflar ve videolar, çekildikleri tarihle birlikte her yıl için ayrı bir klasör olarak *From Immich* adlı klasöre gelir. Albümler aynı adlarla albüm olur, favoriler favori kalır. Arşivlenenler de gelir; çöp kutusundakiler ve kilitli klasör gelmez. Sonra yeniden çalıştırırsan yalnızca yeni olanlar gelir: aynı ad ve boyutta zaten orada olanlar ikinci kez getirilmez.

Immich'te ad verdiğin kişiler, KeptBox yüzlerini bulunca *Kişiler*'de aynı adla görünür. Immich'te gizlediklerin gelmez.

## Dropbox'tan {#from-dropbox}

Bu seçenek yalnızca sunucuyu yöneten kişi bir [Dropbox uygulama anahtarı](/run/settings) tanımladıysa görünür. Pencereden Dropbox'ı
açın, KeptBox'a izin verin ve gösterdiği kodu yapıştırın.

## Bir diskten {#from-a-disk}

Çok sayıda dosya için en hızlı yol, dosyaları doğrudan sunucuda veri klasöründeki `files/<username>/` içine kopyalamaktır.
Kendiliğinden görünürler. Dosyalar kendi disklerinde kalacaksa [diski bağlayın](/run/disks).
