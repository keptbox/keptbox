# Sorular

### Ücretsiz mi? {#is-it-free}

Evet. KeptBox, AGPL-3.0 lisanslı özgür bir yazılımdır. İnsanların ihtiyaç duyduğu özellikler hiçbir zaman ücretli olmayacak, ücretsiz hiçbir özellik de sonradan ücretli hale getirilmeyecek. İşinize yarıyorsa [destek olabilirsiniz](https://github.com/keptbox/keptbox#support-keptbox).

### Hangi cihazlarda çalışır? {#which-devices-does-it-work-on}

Sunucu Linux'ta çalışır. KeptBox'ı kullanmak için her tarayıcıda çalışan bir web uygulaması, bir Android uygulaması ve [Windows, macOS ve Linux için bir program](/use/computer) var.

### iPhone'da çalışır mı? {#does-it-work-on-an-iphone}

Evet, tarayıcıda çalışır. Safari'de sunucunuzun adresini açın. Dosyalarınızı, fotoğraflarınızı, albümlerinizi ve müziklerinizi görebilir, paylaşım ve yükleme yapabilirsiniz. Yeni fotoğraflar henüz
sunucuya kendiliğinden gitmez. Bunun için gereken uygulama [yol haritasında](/about/roadmap). Android'de bu özellik şimdiden çalışıyor.

### Fotoğraflar için mi, dosyalar için mi? {#is-it-for-photos-or-for-files}

İkisi de aynı yerde. Fotoğraflarınızı zaman çizelgesinde, haritada, albümlerde ve içlerindeki kişilere göre görebilir, anılarınıza bakabilir, fotoğraflardaki yazıları arayabilir ve
aynı fotoğrafın fazladan kopyalarını temizleyebilirsiniz. Dosyalar için klasörler, belge içinde arama, eski sürümler, paylaşım ve WebDAV var. [Tüm özellikler](/start/features)

### Elimdeki fotoğraf ve dosyaları kullanabilir miyim? {#can-it-use-the-photos-and-files-i-already-have}

Evet. [Bir disk bağlayın](/run/disks) ya da bir klasörü `files/<username>/` içine kopyalayın. İçindekiler olduğu gibi görünür. KeptBox başka hizmetlerden de
[dosyalarınızı getirir](/use/bring-in). Immich'ten albümleri, favorileri ve kişilerin adlarını da alır.

### Dosyalarımı burada saklamak güvenli mi? {#is-it-safe-to-keep-my-files-in-it}

Dosyalarınız diskinizde sıradan dosyalar olarak kalır. Silme ve üzerine yazma işlemlerini geri alabilir, hatta bütün bir klasörü eski haline döndürebilirsiniz. Her değişiklikten önce
3.800'den fazla otomatik test başarıyla tamamlanır. Dosyaları, hesapları ve bağlantıları koruyan kod, kasıtlı saldırılarla sınanır. [Nasıl denetleniyor?](/about/security)

Dosyalarınızı nerede saklarsanız saklayın, ikinci bir kopyasını tutun. Yer gösterirseniz KeptBox [her gece yedek alır](/run/backups).

### Klasörü başka programlarla kullanmaya devam edebilir miyim? {#can-i-keep-using-the-folder-with-other-programs}

Evet. `files/<username>/` içindeki dosyaları istediğiniz gibi değiştirebilirsiniz; KeptBox değişiklikleri takip eder. Ancak orada değiştirilen dosyaların eski sürümleri tutulmaz, çünkü KeptBox değişikliği ancak olduktan sonra görür.

### Nerede çalışabilir? {#where-can-it-run}

64 bit işlemcili bir Linux sunucuda: Ubuntu, Debian, Fedora ya da başka bir dağıtım; bir bilgisayarda, Raspberry Pi'da veya kiralık bir sunucuda. Docker çalıştıran ve 64 bit işlemcili bir NAS üzerinde de imaj çalışmalıdır.

### İnternet olmadan çalışır mı? {#does-it-work-without-the-internet}

Evet, evde her şey kendi ağınızda çalışır. Harita görüntüleri için internet gerekir.

### Birden fazla kişi kullanabilir mi? {#can-several-people-use-it}

Evet. Herkesin kendi dosyalarının bulunduğu bir [hesabı](/run/people) olur; klasörleri ve albümleri [paylaşabilirsiniz](/use/sharing).

### Disk dolduğunda ne olur? {#what-happens-when-the-disk-is-full}

Disk tamamen dolmadan önce yüklemeler reddedilir; böylece veritabanına hâlâ yazılabilir, siz de giriş yapıp bir şeyler silebilirsiniz.

### Kim geliştiriyor? {#who-makes-it}

Kıdemli bir yazılım mühendisi ve bir yapay zekâ olan Claude, ekip olarak. KeptBox'ın ne olacağına ve nasıl hissettirmesi gerektiğine mühendis karar verir; her gün gerçek bir ev sunucusunda ve gerçek telefonlarda kullanır, her derlemeyi dener ve yeterince iyi olmayanları geri gönderir. KeptBox, yüzlerce böyle turun sonucunda ortaya çıktı.

Her değişikliğin tüm testlerden geçmesi gerekir ve her karar [gerekçeleriyle birlikte yazılıdır](https://github.com/keptbox/keptbox/tree/main/docs/adr); böylece yapılan işi kendiniz değerlendirebilirsiniz.
