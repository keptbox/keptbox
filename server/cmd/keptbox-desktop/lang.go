package main

import (
	"os"
	"runtime"
	"strings"

	"fyne.io/fyne/v2/lang"
)

// The window's words in the person's language (K1808), the English text the key, as in the web app and
// the phone app. Turkish first; the other languages of the apps follow.
var catalogs = map[string]map[string]string{
	"tr": {
		"The disk of this folder is not connected to the server.": "Bu klasörün diski sunucuya bağlı değil.",
		"Disk on the server":        "Sunucudaki disk",
		"You can only read it":      "Yalnızca okuyabilirsiniz",
		"A new folder “%s” on “%s”": "“%[2]s” içinde yeni bir klasör: “%[1]s”",
		"%s free":                   "%s boş",
		"From %s":                   "%s paylaştı",
		"Not connected":             "Bağlı değil",
		"New folder":                "Yeni klasör",
		"Create":                    "Oluştur",
		"Name":                      "Ad",
		"KeptBox %s is out":         "KeptBox %s çıktı",
		"Open KeptBox to get it.":   "Almak için KeptBox'ı açın.",
		"Download":                  "İndir",
		"KeptBox %s is ready":       "KeptBox %s hazır",
		"Start again":               "Yeniden başlat",
		"Install":                   "Kur",
		"Installing…":               "Kuruluyor…",
		"The new version could not be installed. The one you have goes on.\n%s": "Yeni sürüm kurulamadı. Elinizdeki sürüm çalışmaya devam eder.\n%s",
		"Look for new versions":                                  "Yeni sürümleri ara",
		"Once a day, on GitHub. Nothing is installed by itself.": "Günde bir kez, GitHub'da. Hiçbir şey kendiliğinden kurulmaz.",
		"%d folders are only on the server":                      "%d klasör yalnızca sunucuda",
		"All folders are on this computer":                       "Tüm klasörler bu bilgisayarda",
		"Choose folders…":                                        "Klasörleri seç…",
		"Folders on this computer":                               "Bu bilgisayardaki klasörler",
		"Folders to sync":                                        "Eşitlenecek klasörler",
		"Folders you untick stay on the server. Their files go from this computer once the server is sure to have them.": "İşaretini kaldırdığınız klasörler sunucuda kalır. Dosyaları, sunucuda olduklarından emin olununca bu bilgisayardan kaldırılır.",
		"Gone from this computer, kept on the server":                                                                    "Bu bilgisayardan gitti, sunucuda kaldı",
		"Loading…":                    "Yükleniyor…",
		"Save":                        "Kaydet",
		"There are no folders in it.": "İçinde klasör yok.",
		"This folder has files on demand. All of it is shown, and nothing takes space until it is opened.":                         "Bu klasörde isteğe bağlı dosyalar var. Tamamı gösterilir ve açılana kadar hiçbiri yer kaplamaz.",
		"This folder has files that are not on the server, such as links or temporary files. It stays here.":                       "Bu klasörde bağlantılar veya geçici dosyalar gibi sunucuda olmayan dosyalar var. Burada kalır.",
		"This folder is not kept on this computer, so what is here under its name is not synced. Give it another name to sync it.": "Bu klasör bu bilgisayarda tutulmuyor, bu yüzden burada onun adı altındakiler eşitlenmiyor. Eşitlemek için ona başka bir ad verin.",
		"“%s” is only on the server": "“%s” yalnızca sunucuda",
		"%d files, %s":               "%d dosya, %s",
		"%d min ago":                 "%d dk önce",
		"%d of %d files":             "%d / %d dosya",
		"%d only on the server":      "%d tanesi yalnızca sunucuda",
		"%d%%":                       "%%%d",
		"%s of %s":                   "%s / %s",
		"%s of %s used":              "%s / %s kullanıldı",
		"%s used":                    "%s kullanıldı",
		"%s/s":                       "%s/sn",
		"About":                      "Hakkında",
		"Account":                    "Hesap",
		"Activity":                   "Etkinlik",
		"All":                        "Tümü",
		"Appearance":                 "Görünüm",
		"As the system":              "Sistemle aynı",
		"Brought":                    "Getirilenler",
		"Checking your files":        "Dosyalarınız kontrol ediliyor",
		"Choose your folders":        "Klasörlerinizi seçin",
		"Dark":                       "Koyu",
		"Deleted":                    "Silinenler",
		"Download speed":             "İndirme hızı",
		"Enter the code from your authenticator app, or one of your recovery codes.": "Doğrulama uygulamanızdaki kodu ya da kurtarma kodlarınızdan birini girin.",
		"Files are shown here and download when you open them.":                      "Dosyalar burada gösterilir ve açtığınızda indirilir.",
		"For %d hours": "%d saat boyunca",
		"General":      "Genel",
		"In the background, without this window.": "Bu pencere olmadan, arka planda.",
		"It goes on by itself at %s.":             "%s saatinde kendiliğinden devam eder.",
		"Last checked: %s":                        "Son kontrol: %s",
		"Light":                                   "Açık",
		"Many files are gone from “%s”":           "“%s” klasöründen birçok dosya kayboldu",
		"Marks what is kept, and adds KeptBox to the right-click menu.":                     "Eşitlenen dosyaları işaretler ve sağ tık menüsüne KeptBox'ı ekler.",
		"Missing here: %d. Missing on the server: %d. Nothing is deleted until you say so.": "Burada eksik: %d. Sunucuda eksik: %d. Siz söyleyene kadar hiçbir şey silinmez.",
		"Network":                   "Ağ",
		"No limit":                  "Sınır yok",
		"Nothing here yet":          "Burada henüz bir şey yok",
		"Older versions":            "Eski sürümler",
		"Open":                      "Aç",
		"Open here":                 "Bu bilgisayarda aç",
		"Open its folder":           "Klasörünü aç",
		"Open on the web":           "Web'de aç",
		"Open the file":             "Dosyayı aç",
		"Recent activity":           "Son etkinlik",
		"Search by name":            "Ada göre ara",
		"See all":                   "Tümünü gör",
		"Sent":                      "Gönderilenler",
		"Server address":            "Sunucu adresi",
		"Share…":                    "Paylaş…",
		"Sign in to KeptBox":        "KeptBox'a giriş yap",
		"Some files are not synced": "Bazı dosyalar eşitlenmedi",
		"Stop syncing this folder…": "Bu klasörün eşitlenmesini durdur…",
		"The most it may take, so that others on the line are not slowed down.": "Hattaki diğerleri yavaşlamasın diye kullanabileceği en yüksek hız.",
		"These need your attention": "Bunlarla ilgilenmeniz gerekiyor",
		"Today":                     "Bugün",
		"Try all again":             "Tümünü yeniden dene",
		"Two-step sign-in":          "İki adımlı giriş",
		"Until I resume it":         "Devam ettirene kadar",
		"Upload speed":              "Yükleme hızı",
		"What is in either folder goes to the other, and stays the same from then on.": "Birindeki her şey öbürüne gider ve o andan sonra aynı kalır.",
		"Yesterday": "Dün",
		"Your files on this computer and on your own server, always the same.": "Bu bilgisayardaki ve kendi sunucunuzdaki dosyalarınız her zaman aynı.",
		"about %d days left":                           "yaklaşık %d gün kaldı",
		"about %d h left":                              "yaklaşık %d sa kaldı",
		"about %d min left":                            "yaklaşık %d dk kaldı",
		"The Finder did not change its sidebar for %s": "Finder, %s için kenar çubuğunu değiştiremedi",
		"Turn KeptBox on in System Settings, under Login Items & Extensions. Then the Finder marks your files.": "KeptBox'ı Sistem Ayarları'nda, Oturum Açma Öğeleri ve Genişletmeler altından açın. Ardından Finder dosyalarınızı işaretler.",
		"Turn this off and on again: Windows no longer has what it needs for the icons.":                        "Bunu kapatıp yeniden açın: simgeler için gereken parça Windows'ta artık yok.",
		"Windows needs your permission once for the icons.":                                                     "Windows, simgeler için bir kez izninizi istiyor.",
		"Sign out of Windows and in once if the icons do not show in File Explorer.":                            "Simgeler Dosya Gezgini'nde görünmüyorsa Windows oturumunuzu kapatıp yeniden açın.",
		"GitHub could not be asked. KeptBox tries again tomorrow.":                                              "GitHub'a sorulamadı. KeptBox yarın yeniden deneyecek.",
		"Looking…": "Kontrol ediliyor…",
		"This is the newest version. Last looked: %s": "En yeni sürüm bu. Son kontrol: %s",
		"Look now":              "Şimdi kontrol et",
		"Status icons on files": "Dosyalardaki durum simgeleri",
		"Each file shows whether it is on the server or on its way.": "Her dosya sunucuda mı yoksa yolda mı olduğunu gösterir.",
		"Your KeptBox folders in the Finder’s sidebar.":              "KeptBox klasörleriniz Finder'ın kenar çubuğunda durur.",
		"KeptBox in File Explorer, beside your disks.":               "KeptBox, Dosya Gezgini'nde disklerinizin yanında durur.",
		"Show like a disk":        "Disk gibi göster",
		"just now":                "az önce",
		"less than a minute left": "bir dakikadan az kaldı",
		"yesterday %s":            "dün %s",
		"While files are on demand, only your account can access this folder.":                                                   "İsteğe bağlı dosyalar açıkken bu klasöre yalnızca sizin hesabınız erişebilir.",
		"Deleted and replaced files can still take up space. Quit KeptBox and show hidden files to find them in .keptbox/trash.": "Silinen ve değiştirilen dosyalar hâlâ yer kaplayabilir. Bunları .keptbox/trash içinde bulmak için KeptBox’tan çıkın ve gizli dosyaları gösterin.",
		"Files needing attention: %d": "İlgilenmeniz gereken dosya sayısı: %d",
		"Try again":                   "Yeniden dene",
		"Put back":                    "Geri koy",
		"Delete them":                 "Sil",
		"Sync has stopped for the folders below. Choose what to do with the missing files.": "Aşağıdaki klasörlerin eşitlenmesi durdu. Eksik dosyalar için ne yapılacağını seçin.",
		"Account storage is unavailable.": "Hesabın depolama bilgisi alınamadı.",
		"Files on demand":                 "İsteğe bağlı dosyalar",
		"Online only":                     "Yalnızca çevrimiçi",
		"Whole folder":                    "Tüm klasör",
		"This folder is not ready. Check the overview.": "Bu klasör hazır değil. Durum sekmesine bakın.",
		"Manage files…":       "Dosyaları yönet…",
		"Keep on this device": "Bu cihazda tut",
		"Free up space":       "Yer aç",
		"%d files on this device (%s). Online files download when opened.": "Bu cihazda %d dosya var (%s). Çevrimiçi dosyalar açılınca indirilir.",
		"A folder on your server":    "Sunucunuzda bir klasör",
		"Both folders are the same.": "İki klasör aynı.",
		"Cancel":                     "Vazgeç",
		"Cannot sync now":            "Şu an eşitlenemiyor",
		"Choose…":                    "Seç…",
		"Choose the folders":         "Klasörleri seçin",
		"Choose this folder":         "Bu klasörü seç",
		"Code":                       "Kod",
		"Back":                       "Geri",
		"All kept":                   "Hepsi yedekli",
		"%d files, %s: the same here and on your server.": "%d dosya, %s: burada ve sunucunuzda aynı.",
		"Show in Dolphin": "Dolphin'de göster",
		"Dolphin's plugins did not come with this program:\nput keptboxoverlay.so and keptboxactions.so beside it.": "Dolphin eklentileri bu programla gelmemiş:\nkeptboxoverlay.so ve keptboxactions.so dosyalarını yanına koyun.",
		"Log out and in once: then Dolphin marks what is kept.":                                                     "Bir kez oturumu kapatıp açın: sonra Dolphin yedekli olanı işaretler.",
		"Dolphin marks what is kept. Open it again if it was open.":                                                 "Dolphin yedekli olanı işaretliyor. Açıksa kapatıp yeniden açın.",
		"Overview":           "Durum",
		"Folders":            "Klasörler",
		"Settings":           "Ayarlar",
		"Sent to the server": "Sunucuya gönderildi",
		"Brought here":       "Buraya getirildi",
		"Changed on both sides: yours kept as “%s”": "İki tarafta da değişti: sizinki “%s” olarak saklandı",
		"Renamed from “%s”":                         "Eski adı: “%s”",
		"Deleted here: to the server's trash":       "Burada silindi: sunucunun çöp kutusuna",
		"Deleted on the server: to the trash here":  "Sunucuda silindi: buradaki çöp kutusuna",
		"KeptBox needs you":                         "KeptBox sizi bekliyor",
		"Many files are gone from one side at once. Open KeptBox to say whether you deleted them.": "Bir tarafta aynı anda birçok dosya kayboldu. Siz mi sildiniz, söylemek için KeptBox'ı açın.",
		"Both versions kept": "İki sürüm de saklandı",
		"%s was changed here and on the server. Both are kept: yours as “%s”.":          "%s hem burada hem sunucuda değişti. İkisi de saklandı: sizinki “%s” olarak.",
		"%d files were changed here and on the server. Both versions of each are kept.": "%d dosya hem burada hem sunucuda değişti. Her birinin iki sürümü de saklandı.",
		"%d of %d · %s":             "%d / %d · %s",
		"Add a folder":              "Klasör ekle",
		"Not chosen yet":            "Henüz seçilmedi",
		"Open the folder “%s”":      "“%s” klasörünü aç",
		"Quit KeptBox":              "KeptBox'ı kapat",
		"Stop syncing this folder?": "Bu klasörün eşitlenmesi durdurulsun mu?",
		"That folder is not there.": "O klasör yok.",
		"%s and %s stay as they are; nothing is deleted. They are no longer kept the same.":      "%s ve %s olduğu gibi kalır; hiçbir şey silinmez. Yalnız artık aynı tutulmazlar.",
		"That folder is in a folder already kept the same, or holds one. Choose another.":        "Bu klasör zaten eşitlenen bir klasörün içinde ya da onu içeriyor. Başka bir klasör seçin.",
		"That server folder is in a folder already kept the same, or holds one. Choose another.": "Bu sunucu klasörü zaten eşitlenen bir klasörün içinde ya da onu içeriyor. Başka bir klasör seçin.",
		"Delete them on the other side too?":                                                     "Öbür tarafta da silinsin mi?",
		"My files":                                                                               "Dosyalarım",
		"Needs you":                                                                              "Sizi bekliyor",
		"Needs you: many files are gone":                                                         "Sizi bekliyor: birçok dosya kayıp",
		"Nothing goes until you resume.":                                                         "Devam ettirene kadar hiçbir şey gitmez.",
		"Nothing is deleted, here or on the server. The sync stops until you sign in again.":     "Ne burada ne sunucuda hiçbir şey silinmez. Yeniden girene kadar eşitleme durur.",
		"Not signed in": "Giriş yapılmadı",
		"That code is not right. Codes change every 30 seconds: try the one shown now.": "Kod doğru değil. Kodlar 30 saniyede bir değişir: şu an görüneni deneyin.",
		"Enter the code from your authenticator app.":                                   "Doğrulama uygulamanızdaki kodu girin.",
		"On this computer":        "Bu bilgisayarda",
		"On %s":                   "%s üzerinde",
		"the server":              "Sunucu",
		"Open KeptBox":            "KeptBox'ı aç",
		"Password":                "Parola",
		"Pause":                   "Duraklat",
		"Paused":                  "Duraklatıldı",
		"Resume":                  "Devam et",
		"Sign in":                 "Giriş yap",
		"Sign out":                "Çıkış yap",
		"Sign out?":               "Çıkış yapılsın mı?",
		"Start syncing":           "Eşitlemeyi başlat",
		"Start with the computer": "Bilgisayarla birlikte başla",
		"Syncing":                 "Eşitleniyor",
		"Syncing…":                "Eşitleniyor…",
		"Sync now":                "Şimdi eşitle",
		"The server cannot be reached. Check its address.": "Sunucuya ulaşılamıyor. Adresini kontrol edin.",
		"Too many tries. Wait a minute and try again.":     "Çok fazla deneme. Bir dakika bekleyip yeniden deneyin.",
		"Up to date":                                              "Güncel",
		"Username or email":                                       "Kullanıcı adı veya e-posta",
		"Wrong name or password.":                                 "Ad veya parola yanlış.",
		"A new folder “%s” in My files":                           "Dosyalarım içinde yeni bir klasör: “%s”",
		"%s It tries again by itself.":                            "%s Kendiliğinden yeniden dener.",
		"the server asks you to sign in again":                    "Sunucu yeniden giriş yapmanızı istiyor",
		"the session could not be read from the system's keyring": "Oturum, sistemin anahtar zincirinden okunamadı",
		"KeptBox is already running":                              "KeptBox zaten çalışıyor",
		"Move KeptBox to the Applications folder first, then open it from there.": "Önce KeptBox'ı Uygulamalar klasörüne taşıyın, sonra oradan açın.",
		"About KeptBox":      "KeptBox Hakkında",
		"Services":           "Servisler",
		"Hide KeptBox":       "KeptBox'ı Gizle",
		"Hide Others":        "Diğerlerini Gizle",
		"Show All":           "Tümünü Göster",
		"Window":             "Pencere",
		"Minimize":           "Küçült",
		"Zoom":               "Büyüt",
		"Bring All to Front": "Tümünü Öne Getir",
		"Enter Full Screen":  "Tam Ekrana Geç",
	},
}

// language is the system's, two letters.
var language = systemLanguage(runtime.GOOS, os.Getenv, lang.SystemLocale().LanguageString())

// systemLanguage is the language of system, the desktop's own word for it, or on Linux what the environment asks for first.
// On macOS and Windows the environment only has it from a terminal, whose language is often another than the person's.
func systemLanguage(goos string, env func(string) string, system string) string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if goos == "darwin" || goos == "windows" {
			break
		}
		if v := env(k); len(v) >= 2 && v != "C" && v != "POSIX" {
			return strings.ToLower(v[:2])
		}
	}
	if len(system) >= 2 {
		return strings.ToLower(system[:2])
	}
	return "en"
}

// T is s in the person's language, or s.
func T(s string) string {
	if t, ok := catalogs[language][s]; ok {
		return t
	}
	return s
}

// TS is a message of the server's in the person's language, as the web app says it, or the message.
func TS(s string) string {
	if t, ok := serverCatalogs[language][s]; ok {
		return t
	}
	return s
}

// English keys for the next translation pass.
const (
	freeHelp      = "Free up space keeps the file here if the server cannot verify it in 2 minutes or among the first 16 files of the same size. If it finds a duplicate, KeptBox downloads this file too, to check it."
	copyCount     = "%d files, %.1f MB only on this computer"
	showCopies    = "Show"
	removeCopies  = "Remove"
	copiesTitle   = "Local safety copies"
	removeTitle   = "Permanently remove these safety copies?"
	removeWarning = "These may be your only copies. You cannot undo this."
)
