# Nasıl ayrılınır

İstediğiniz herhangi bir gün hiçbir şey kaybetmeden KeptBox'ı kullanmayı bırakabilmelisiniz. İptal edilecek hiçbir şey yok.

## Dosyalarınız zaten orada {#your-files-are-already-there}

Veri klasöründeki `files/<username>/` içinde, kendi adlarıyla duran sıradan klasörlerdeki sıradan dosyalardır. KeptBox'ı durdurun ve
bu klasörü istediğiniz yere kopyalayın. Okumak için hiçbir programa gerek yoktur.

## Sunucuya erişiminiz olmadan {#without-access-to-the-server}

*Ayarlar → Dosyalar → Tüm dosyalarımı dışa aktar* size her şeyi tek bir zip olarak verir.

## Birlikte gelmeyenler {#what-does-not-come-along}

- **Kasa.** Dosyaları diskte şifrelidir; bu yüzden önce onları dışarı çıkarın: kasada seçip indirin veya
  **Dosyalarım'a taşı** seçeneğini seçin.
- **Albümler, kişi adları, paylaşımlar ve bağlantılar** dosyalarda değil, veritabanında tutulur. Bir albümdeki fotoğraflar kendi klasörlerinde kalır.
- **Eski sürümler ve çöp kutusu**, veri klasöründeki `.kept/` içinde yalnızca KeptBox'ın bildiği adlarla durur. Hâlâ ihtiyacınız olanları geri yükleyin.

## Kaldırma {#removing-it}

Docker kullanıyorsanız `compose.yml` dosyasının bulunduğu yerde `docker compose down` komutunu çalıştırın. systemd kullanıyorsanız `sudo systemctl disable --now keptbox` komutunu çalıştırın. İkisi de
veri klasörüne dokunmaz. Dosyalarınızın sizde olduğundan emin olduktan sonra veri klasörünü kendiniz silin.
