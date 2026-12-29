# Kasa

Kasa, sunucuyu yöneten kişi dahil başka kimsenin okumaması gereken birkaç dosyanız içindir. Bu dosyalar gönderilmeden önce
tarayıcınızda, telefonunuzda veya bilgisayarınızda şifrelenir. Sunucu ne adlarını ne de içindekileri görür.

<Shot name="vault" alt="Açık durumdaki Kasa" />

## Kasa oluşturma {#make-one}

1. **Kasa** bölümünü açın. Tarayıcıda bunun için sunucunuzun `https://` adresi gerekir.
2. En az 10 karakterlik bir parola belirleyin. Hesap parolanızdan farklı bir parola kullanın.
3. **Kurtarma anahtarını saklayın.** Yalnızca bir kez gösterilir ve parolayı unutursanız içeri girmenin tek yoludur. Bu sunucu
   dışında başka bir yerde saklayın.

Hem parolayı hem de kurtarma anahtarını kaybederseniz dosyalar kalıcı olarak gider. Kimse onları sizin için açamaz.

## Kullanım {#use-it}

- Kasa parolasıyla açılır; etkinleştirdiyseniz geçiş anahtarı veya parmak izinizle de açabilirsiniz.
- Fotoğraflar ve filmler her yerde olduğu gibi aynı görüntüleyicide açılır. Uygulamada bir film küçük bir pencerede ya da arka planda da oynar; o zaman telefon yalnızca kasadan bir şeyin oynadığını söyler, ne olduğunu değil.
- **Burada sildikleriniz kalıcı olarak gider.** Kimsenin açamayacağı çöp kutusuna gitmez.
- Kasaya taşınan dosya önce şifrelenir, ardından aslı ve eski sürümleri silinir. Yedekler gibi daha önceki kopyalar olduğu
  gibi kalır: dosya bundan sonrası için güvendedir, öncesi için değil.
- Tarayıcıda bir klasörü olduğu gibi açık kasaya sürükleyip bırakabilir veya **Klasör yükle** ile seçebilirsiniz. Yükleme yarıda mı kaldı? Aynı klasörü
  yeniden ekleyin. Kasada zaten bulunan dosyalar tekrar gönderilmez.
- Bir telefon, kasa kilitliyken bile [klasörleri kasaya yedekleyebilir](/use/phone-backup). Bu şekilde dosya ekleyebilir ama
  okuyamaz. Bilgisayarınız da [masaüstü programıyla](/use/computer#into-the-vault) aynısını yapabilir. Telefonunuz veya bilgisayarınız kaybolursa
  cihazı **Cihazlar** altındaki listeden çıkarın. Cihaz listede yoksa ya da tanıdığı kasa sunucunuzdakinden farklıysa
  o cihazda kasa parolasını girene kadar hiçbir şey göndermez.
- Uygulamada kasanın **yalnızca uygulamada** açılmasını seçebilirsiniz. Ele geçirilen bir sunucu parolanızı isteyen web
  sayfasını değiştirebilir; ancak uygulama sunucudan gelmez.

## Sunucunun yine de gördükleri {#what-the-server-still-sees}

Kaç dosya olduğu, boyutları ve ne zaman değiştikleri.

## Nasıl korunuyor {#how-it-is-protected}

Her dosyanın kendi anahtarı vardır ve AES-256-GCM ile şifrelenir. Hepsini açan anahtar yalnızca kasa parolanızla (Argon2id) veya kurtarma anahtarınızla açılır; ikisi de sizde kalır. [Tasarımın tamamı](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) ve
[kendi incelememiz](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) herkese açıktır, böylece herkes bunları kontrol edebilir.

Yeri doldurulamayacak her şeyde olduğu gibi, kasadakilerin de ikinci bir kopyası olsun.
