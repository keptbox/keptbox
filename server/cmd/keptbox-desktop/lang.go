package main

import (
	"os"
	"strings"

	"fyne.io/fyne/v2/lang"
)

// The window's words in the person's language (K1808), the English text the key, as in the web app and
// the phone app. Turkish first; the other languages of the apps follow.
var catalogs = map[string]map[string]string{
	"tr": {
		"Files needing attention: %d": "İlgilenmeniz gereken dosya sayısı: %d",
		"Try again":                   "Yeniden dene",
		"%s\nMissing here: %d. Missing on the server: %d.": "%s\nBurada eksik: %d. Sunucuda eksik: %d.",
		"Put back":    "Geri koy",
		"Delete them": "Sil",
		"Sync has stopped for the folders below. Choose what to do with the missing files.": "Aşağıdaki klasörlerin eşitlenmesi durdu. Eksik dosyalar için ne yapılacağını seçin.",
		"Account storage is unavailable.":               "Hesabın depolama bilgisi alınamadı.",
		"%s used. This account has no quota.":           "%s kullanıldı. Bu hesabın kotası yok.",
		"%s of %s used on this account.":                "Bu hesapta %s / %s kullanıldı.",
		"Files on demand":                               "İsteğe bağlı dosyalar",
		"Online only":                                   "Yalnızca çevrimiçi",
		"Whole folder":                                  "Tüm klasör",
		"This folder is not ready. Check the overview.": "Bu klasör hazır değil. Durum sekmesine bakın.",
		"Manage files…":                                 "Dosyaları yönet…",
		"Keep on this device":                           "Bu cihazda tut",
		"Free up space":                                 "Yer aç",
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
		"Overview":              "Durum",
		"Folders":               "Klasörler",
		"Settings":              "Ayarlar",
		"Signed in as %s on %s": "%s olarak %s sunucusunda oturum açık",
		"Recently":              "Son işlemler",
		"Sent to the server":    "Sunucuya gönderildi",
		"Brought here":          "Buraya getirildi",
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
		"Open %s":                   "%s klasörünü aç",
		"Stop syncing this folder?": "Bu klasörün eşitlenmesi durdurulsun mu?",
		"That folder is not there.": "O klasör yok.",
		"%s and %s stay as they are; nothing is deleted. They are no longer kept the same.":                                   "%s ve %s olduğu gibi kalır; hiçbir şey silinmez. Yalnız artık aynı tutulmazlar.",
		"That folder is in a folder already kept the same, or holds one. Choose another.":                                     "Bu klasör zaten eşitlenen bir klasörün içinde ya da onu içeriyor. Başka bir klasör seçin.",
		"That server folder is in a folder already kept the same, or holds one. Choose another.":                              "Bu sunucu klasörü zaten eşitlenen bir klasörün içinde ya da onu içeriyor. Başka bir klasör seçin.",
		"Delete them on the other side too?":                                                                                  "Öbür tarafta da silinsin mi?",
		"Keep a folder of this computer the same\nas a folder on your KeptBox server.":                                        "Bu bilgisayardaki bir klasörü KeptBox\nsunucunuzdaki bir klasörle aynı tutun.",
		"Choose the folder here and the folder on your\nserver that are kept the same. What is in\neither goes to the other.": "Burada ve sunucunuzda aynı tutulacak\nklasörleri seçin. Birindeki her şey\nöbürüne de gider.",
		"Last looked %s · %d sent, %d brought, %d to the trash, %d conflicts":                                                 "Son bakış %s · %d gönderildi, %d getirildi, %d çöpe, %d çakışma",
		"Many files are gone from one side at once. If you deleted them, let the sync go on; if not, put them back first.":    "Bir tarafta birden çok dosya kayboldu. Siz sildiyseniz eşitleme sürsün; silmediyseniz önce onları geri koyun.",
		"My files":                       "Dosyalarım",
		"Name":                           "Ad",
		"Needs you":                      "Sizi bekliyor",
		"Needs you: many files are gone": "Sizi bekliyor: birçok dosya kayıp",
		"Nothing goes until you resume.": "Devam ettirene kadar hiçbir şey gitmez.",
		"Nothing is deleted, here or on the server. The sync stops until you sign in again.": "Ne burada ne sunucuda hiçbir şey silinmez. Yeniden girene kadar eşitleme durur.",
		"Not signed in": "Giriş yapılmadı",
		"Two-step sign-in is on for this account.\nEnter the code from your authenticator app,\nor one of your recovery codes.": "Bu hesapta iki adımlı giriş açık.\nDoğrulama uygulamanızdaki kodu\nya da kurtarma kodlarınızdan birini girin.",
		"That code is not right. Codes change every 30 seconds: try the one shown now.":                                         "Kod doğru değil. Kodlar 30 saniyede bir değişir: şu an görüneni deneyin.",
		"Enter the code from your authenticator app.":                                                                           "Doğrulama uygulamanızdaki kodu girin.",
		"On this computer":        "Bu bilgisayarda",
		"On %s":                   "%s üzerinde",
		"the server":              "Sunucu",
		"Open KeptBox":            "KeptBox'ı aç",
		"Password":                "Parola",
		"Pause":                   "Duraklat",
		"Paused":                  "Duraklatıldı",
		"Resume":                  "Devam et",
		"Server":                  "Sunucu",
		"Sign in":                 "Giriş yap",
		"Sign out":                "Çıkış yap",
		"Sign out?":               "Çıkış yapılsın mı?",
		"Start syncing":           "Eşitlemeyi başlat",
		"Start with the computer": "Bilgisayarla birlikte başla",
		"Syncing":                 "Eşitleniyor",
		"Syncing…":                "Eşitleniyor…",
		"Sync now":                "Şimdi eşitle",
		"The server cannot be reached. Check its address.":             "Sunucuya ulaşılamıyor. Adresini kontrol edin.",
		"They go to the trash there, and can be brought back from it.": "Orada çöp kutusuna giderler ve oradan geri getirilebilirler.",
		"Too many tries. Wait a minute and try again.":                 "Çok fazla deneme. Bir dakika bekleyip yeniden deneyin.",
		"Up to date":                                              "Güncel",
		"Username or email":                                       "Kullanıcı adı veya e-posta",
		"Wrong name or password.":                                 "Ad veya parola yanlış.",
		"Yes, I deleted them":                                     "Evet, ben sildim",
		"Your files are on their way.":                            "Dosyalarınız yolda.",
		"A new folder “%s” in My files":                           "Dosyalarım içinde yeni bir klasör: “%s”",
		"%s It tries again by itself.":                            "%s Kendiliğinden yeniden dener.",
		"the server asks you to sign in again":                    "Sunucu yeniden giriş yapmanızı istiyor",
		"the session could not be read from the system's keyring": "Oturum, sistemin anahtar zincirinden okunamadı",
	},
}

// language is the system's, two letters.
var language = func() string {
	for _, v := range []string{os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")} {
		if len(v) >= 2 && v != "C" && v != "POSIX" {
			return strings.ToLower(v[:2])
		}
	}
	if l := lang.SystemLocale().LanguageString(); len(l) >= 2 {
		return strings.ToLower(l[:2])
	}
	return "en"
}()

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
