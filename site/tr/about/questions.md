# Sorular

### Ücretsiz mi? {#is-it-free}

Evet. KeptBox, AGPL-3.0 lisanslı özgür bir yazılımdır. İnsanların ihtiyaç duyduğu özellikler hiçbir zaman ücretli olmayacak, ücretsiz hiçbir özellik de sonradan ücretli hale getirilmeyecek. İşinize yarıyorsa [destek olabilirsiniz](https://github.com/keptbox/keptbox#support-keptbox).

### iPhone için uygulama var mı? Peki bilgisayarım için? {#is-there-an-app-for-iphone-for-my-computer}

Henüz yok. iPhone'da tarayıcıdan web uygulamasını kullanın. Bilgisayarda web uygulamasını kullanabilir ya da dosyalarınıza [ağ sürücüsü](/use/webdav) olarak erişebilirsiniz. Bir masaüstü programı ve iOS uygulaması [yol haritasında](/about/roadmap) yer alıyor.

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

Kıdemli bir yazılım mühendisi ve bir yapay zekâ olan Claude, ekip olarak. KeptBox'ın ne olacağına ve nasıl hissettirmesi gerektiğine mühendis karar verir; her gün gerçek bir ev sunucusunda ve gerçek telefonlarda kullanır, her derlemeyi dener ve yeterince iyi olmayanları geri gönderir. Kodun çoğunu Claude yazar. KeptBox, yüzlerce böyle turun sonucunda ortaya çıktı.

Her değişikliğin tüm testlerden geçmesi gerekir ve her karar [gerekçeleriyle birlikte yazılıdır](https://github.com/keptbox/keptbox/tree/main/docs/adr); böylece yapılan işi kendiniz değerlendirebilirsiniz.
