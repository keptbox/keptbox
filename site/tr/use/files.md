# Dosyalar

<Shot name="files" alt="Dosyalarım içinde bir klasör" />

## Dosya ekleme {#adding-files}

Dosyaları veya klasörleri sayfaya sürükleyin ya da **Yükle** düğmesine basın. Dosya boyutu sınırı yoktur. Bağlantı koparsa
aynı dosyayı yeniden ekleyin; yükleme kaldığı yerden devam eder.

Aynı adda bir dosya zaten varsa KeptBox size sorar. **Değiştir** eskisini bir sürüm olarak saklar, **İkisini de sakla**
yenisini başka bir adla ekler.

Veri klasöründeki `files/<username>/` içine başka yollarla kopyaladığınız dosyalar da görünür.

## Dosyalarla çalışma {#working-with-them}

Bir dosya ya da klasörle yapabileceğiniz her şey için üzerine sağ tıklayın veya üç nokta simgesine basın.

<Shot name="file-menu" alt="Bir klasörün menüsü" />

| Tuş | İşlevi |
|---|---|
| Ok tuşları, Enter | Listede gezinme, açma |
| Boşluk | Seçme |
| Ctrl A | Tümünü seçme |
| Esc | Seçimi temizleme |
| Ctrl C, Ctrl X, Ctrl V | Kopyalama, kesme ve sonra açtığınız klasöre yapıştırma |
| Ctrl Z | Bunlardan sonuncusunu geri alma |
| Delete | Çöp kutusuna taşıma |
| Shift Delete | Sorduktan sonra kalıcı olarak silme |
| Ctrl K | Arama |

Mac'te Ctrl yerine ⌘ kullanın.

Bir kopyalama veya başka bir diske taşıma işlemi biraz zaman alabilir. Bir çubuk işlemin ne kadar ilerlediğini gösterir ve işlemi oradan durdurabilirsiniz: henüz tamamlanmayanlar olduğu yerde kalır. Sayfayı veya uygulamayı kapatsanız da işlem sürer.

## Dosyaları görüntüleme {#looking-at-them}

Resimler, videolar, müzikler, PDF, metin, zip dosyaları ile Word, Excel ve PowerPoint dosyaları tarayıcıda açılır. Yalnızca
görüntülenirler, düzenlenmezler: bir belgede değişiklik yapmak için onu indirin veya [WebDAV](/use/webdav) üzerinden açın.

3B modeller de açılır (`.glb`, `.gltf`, `.obj`, `.stl`): fareyle ya da parmakla çevirin, yakınlaştırın ve animasyonlarını oynatın. Bunları tarayıcınız çizer, bu yüzden
sunucunuza yük olmazlar. Bir modelin resimlerini, modelin onları aradığı klasörde tutun. `.blend` dosyası, Blender'ın içine kaydettiği küçük resmi gösterir.

Dosyalar birer kâğıt yaprağı gibi görünür. Renkleri dosya türüne göre değişir. *Ayarlar → Görünüm* bölümünde üzerlerinde harflerin (PDF, XLS) mi yoksa şekillerin mi görüneceğini ve klasörlerinizin nasıl görüneceğini seçebilirsiniz.

Bir Markdown notu (`.md`), Obsidian'da yazılmış olanlar da dahil, biçimlendirilmiş olarak gösterilir: diğer notlara bağlantıları, resimleri, tabloları ve çağrı kutuları çalışır.

## Dosya arama {#finding-them}

<Shot name="search" alt="Ada ve dosya içeriğine göre arama sonuçları" />

Arama; dosya adlarına, metin dosyalarına, Word ve OpenDocument belgelerine ve metin içeren PDF'lerin içine bakar. Taranmış
bir sayfa ya da bir fotoğraf resimdir: sözcükleri, yönetici [fotoğraflardaki yazıları okumayı](/run/faces#text-in-photos) açtığında bulunur. Harflerdeki nokta ve aksanlar fark etmez: `cicek` araması `çiçek` sonucunu bulur.
[Kasadaki](/use/vault) dosyalar sunucu tarafından okunamadığı için hiç aranmaz.

## Alanı ne kaplıyor {#where-the-room-goes}

Menünün en altındaki **Depolama**, en büyük klasör ve dosyalarınızı gösterir ve temizlik yapmanıza yardımcı olur. Sildikleriniz
çöp kutusundan çıkana kadar yer kaplamaya devam eder.
