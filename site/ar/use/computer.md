---
description: "حافظ على المجلدات في حاسوبك الذي يعمل بنظام Windows أو macOS أو Linux مطابقة لمجلدات خادم KeptBox: ثبّت برنامج سطح المكتب، واختر المجلدات، والملفات عند الطلب."
---

# على حاسوبك

يبقي برنامج الكمبيوتر المجلدات على جهازك مطابقة لما هو على خادمك، أو ينسخها احتياطيًا فقط. وهو لنظامَي Windows وLinux، على أجهزة الحاسوب المزودة بمعالج Intel أو AMD، ولأجهزة Mac. ويتوفر أيضًا تطبيق الويب، وملفاتك على شكل [محرك أقراص شبكة](/use/webdav).

<Shot name="computer" alt="برنامج سطح المكتب أثناء مطابقة الملفات" />

## التثبيت على Windows {#install-it-on-windows}

لنظام Windows 10 وما بعده.

1. نزّل [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) وافتحه.
2. لا يعرف Windows المثبّت بعد ويعرض رسالة "Windows protected your PC". انقر على **More info**، ثم **Run anyway**.
3. يُثبَّت KeptBox لحسابك ويفتح. لا يحتاج إلى صلاحية مسؤول.

## التثبيت على Mac {#install-it-on-a-mac}

لنظام macOS 13 وما بعده، على أجهزة Mac المزودة بمعالج Apple أو Intel.

1. نزّل [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg)، وافتحه ثم اسحب **KeptBox** إلى **Applications**.
2. افتح KeptBox من Applications. لا يعرفه macOS بعد ويعرض أنه لم يُفتح. انقر على **Done**، لا على *Move to Trash*.
3. افتح **System Settings ← Privacy & Security**، وانزل إلى *"KeptBox" was blocked* ثم انقر على **Open Anyway**. قد يطلب macOS ذلك مرة أخرى مع كل إصدار جديد يتم تنزيله.

## التثبيت على Linux {#install-it}

| نظامك | الملف | الطريقة |
|---|---|---|
| أي Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | اجعله قابلًا للتنفيذ ثم افتحه |
| Debian 12 وUbuntu 22.04 وMint 21 وما بعدها | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora وRHEL 9 وما بعدها | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch وManjaro وEndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

<strong>AppImage</strong> هو ملف واحد يعمل دون تثبيت. ضعه في مكان يمكن أن يبقى فيه، مثل مجلد <em>Applications</em> في مجلدك الرئيسي. انقر عليه بزر الفأرة الأيمن، وافتح خصائصه، واسمح بتشغيله كبرنامج (أو استخدم `chmod +x KeptBox-x86_64.AppImage`)، ثم انقر عليه نقرًا مزدوجًا. يضيف نفسه إلى القائمة. هل تظهر رسالة تفيد بأن FUSE مفقود؟ ثبّت `fuse3` أو شغّله باستخدام `--appimage-extract-and-run`.

### إصدارات جديدة مع تحديثات نظامك {#repository}

أضف مستودع حزم KeptBox مرة واحدة، وستصل الإصدارات الجديدة من برنامج الحاسوب مع بقية تحديثات نظامك. إنه موقَّع، لذا يرفض نظامك الحزم التي ليست من عندنا.
لا يهم ما إذا كان KeptBox مثبَّتًا بالفعل.

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

يسألك `dnf` و`zypper` مرة واحدة ما إذا كنت تثق بمفتاح حزم KeptBox.

## البدء {#start}

1. افتح KeptBox وسجّل الدخول بعنوان خادمك وحسابك.
2. اختر ما تريد مزامنته: كل ملفاتك، أو بعض المجلدات.
3. أغلق النافذة. يواصل KeptBox العمل في منطقة الإشعارات بجانب الساعة (وعلى Mac في شريط القوائم). ومن الآن يبدأ مع الحاسوب؛ يمكنك إيقاف ذلك من الإعدادات.

**لديك أكثر من قرص على الخادم؟** اختر ضمن **Disk on the server** أين يذهب المجلد. وما دام القرص غير متصل، ينتظر مجلده، ولا يُحذف أي شيء على أي من الطرفين.

ما تغيّره على الكمبيوتر يظهر على الخادم بعد نحو ثانيتين، والعكس صحيح.

### في الاتجاهين، أو نسخة احتياطية فقط {#backup-only}

تختار ذلك لكل مجلد عند إضافته، ويمكنك تغييره لاحقًا ضمن <strong>Folders</strong>:

| ما الذي يحدث | Keep both the same | Back up only |
| --- | --- | --- |
| ملف جديد أو معدّل على الكمبيوتر | ينتقل إلى الخادم | ينتقل إلى الخادم، وتبقى النسخة القديمة ضمن [إصداراته](/use/undo#old-versions) |
| ملف محذوف على الكمبيوتر | ينتقل إلى سلة المهملات على الخادم | يبقى على الخادم |
| ملف جديد أو معدّل على الخادم | يصل إلى الكمبيوتر | لا يصل |
| ملف محذوف على الخادم | يُحذف من الكمبيوتر أيضًا | يبقى على الكمبيوتر، ولا يُرسل مجددًا إلا عند تعديله |

تجد شرح الخيار الثالث **Back up into the vault** [أدناه](#into-the-vault).

تغيير ذلك لا يحذف شيئًا. عند العودة إلى <strong>Keep both the same</strong>، يصل إلى الكمبيوتر أيضًا ما هو موجود على الخادم فقط.

### بعض المجلدات أو الملفات فقط {#only-some}

ضمن <strong>Folders</strong> يمكنك استبعاد المجلدات الفرعية: فهي تبقى على الخادم ولا تشغل مساحة هنا.

ضمن <strong>Files to sync</strong> (أو <strong>Files to back up</strong>) تختار الملفات التي تُرسل لكل مجلد:

- <strong>Only what I choose</strong>: الصور أو الفيديوهات أو الموسيقى أو المستندات فقط، أو الملفات حسب نهاية اسمها، مثل `mp3, flac`.
- <strong>All but what I choose</strong>: كل شيء ما عدا تلك، مثل `iso, zip`.
- <strong>Hidden files</strong>: أوقف تشغيله وتبقى ملفات مثل `.env` أو `.git` في مكانها.

لا يحذف هذا أي ملف أبدًا. الملف الذي لم يعد متزامنًا يبقى على الحاسوب وعلى الخادم، ولا تعود التغييرات فيه تنتقل من أحدهما إلى الآخر.

تعرض <strong>Files on demand</strong> (Linux) كل الملفات وتنزّل الملف عند فتحه. وتحتاج إلى `fuse3`. فعّلها عند إضافة مجلد، أو لاحقًا ضمن <strong>Folders</strong>.

### إلى الخزنة {#into-the-vault}

يمكنك نسخ مجلد احتياطيًا إلى [خزنتك](/use/vault)، فلا يستطيع حتى الخادم قراءة محتوياته. اختر **Back up into the vault** عند إضافة المجلد،
وأدخل كلمة مرور الخزنة مرة واحدة. بعدها يستمر النسخ تلقائيًا حتى والخزنة مقفلة.

- يُشفَّر كل ملف على الحاسوب قبل إرساله. لا يحتفظ الحاسوب بكلمة المرور ولا بأي مفتاح يفتح الخزنة، ولا يستطيع قراءة ما فيها.
- **تبقى الملفات على حاسوبك كما هي**، ويمكن لأي شخص يستخدمه قراءتها. شفّر قرص الحاسوب أيضًا إذا كنت تخشى ضياع الحاسوب أو سرقته.
- ما تحذفه أو تغيّر اسمه على الحاسوب يبقى في الخزنة. وإذا عدّلت ملفًا، تحتفظ الخزنة بالنسخة الأحدث.
- ما تحذفه من الخزنة لا يعود تلقائيًا. لكن إذا حذفت منها كل ملفات مجلد، تُرسل كلها من جديد.
- فقدت حاسوبك؟ افتح الخزنة في المتصفح أو التطبيق وأزل الحاسوب من القائمة ضمن **الأجهزة**.

لا ينقل هذا الخيار إلى الخزنة أي مجلد سبق أن فعّلت مزامنته أو نسخه احتياطيًا. أوقف مزامنته أولًا، ثم أضفه من جديد مع اختيار **Back up into the vault**، واحذف النسخة
غير المشفّرة من الخادم ومن سلة المهملات عليه.

## سطح المكتب والمستندات والصور {#own-folders}

يُبقي خيار **Back up this computer**، في الصفحة الأولى وضمن <strong>Folders</strong>، هذه المجلدات الثلاثة على خادمك دفعة واحدة. تبقى في مكانها. وعلى الخادم توضع
في مجلد باسم الحاسوب. تُنسخ احتياطيًا فقط، لذا فإن ما تحذفه على الكمبيوتر يبقى على الخادم؛ اختر <strong>Keep both the same</strong> إذا كنت تريد غير ذلك. هل تحتفظ أيضًا بكل محتويات **ملفاتي** على هذا الحاسوب؟ عندها يُستبعد المجلد الذي يحمل اسم الحاسوب من المزامنة حتى لا تتكرر الملفات على الحاسوب. وتُستبعد المجلدات التي يحتفظ بها OneDrive، وكذلك مكتبات Photos وMusic وTV على Mac.

## على البطارية {#on-battery}

**Settings → Pause on battery**: لا يُرسل أو يُجلب أي شيء حتى يُوصل الحاسوب بالكهرباء مجددًا. ويعمل **استئناف** فورًا.

## في مدير الملفات {#in-your-file-manager}

**على Windows وMac** يوجد مفتاحان في الإعدادات:

- **Status icons on files**: علامة صح خضراء تعني على الخادم، وأسهم زرقاء في طريقها إليه، وأحمر لا يمكن حفظه. على Mac يطلب macOS ذلك مرة واحدة في System Settings؛ كما تتضمن قائمة النقر بزر الفأرة الأيمن قائمة KeptBox. على Windows يوافق مسؤول مرة واحدة. سجّل الخروج ثم الدخول إذا لم تظهر الأيقونات.
- **Show like a disk**: مجلدات KeptBox على يسار مستكشف الملفات وفي This PC، أو في الشريط الجانبي لـ Finder.

<strong>في Dolphin</strong>، مدير الملفات في KDE، يظهر لكل ملف ما إذا كان على الخادم، ويتضمن النقر بزر الفأرة الأيمن قائمة KeptBox. فعّلها ضمن <strong>Settings → Show in Dolphin</strong>. تحتاج إلى KDE Plasma 6.

## في قائمة المشاركة {#in-the-share-menu}

يمكن رفع الملفات غير الموجودة في أي من مجلدات KeptBox مباشرة من مكانها. اخترها، وافتح قائمة المشاركة، ثم اختر KeptBox. تعرض نافذة صغيرة الملفات وتسأل إلى أي مجلد على خادمك تذهب؛ وتتذكر آخر مجلد. لا يُستبدل أي شيء على الخادم: فالملف الذي استُخدم اسمه يحصل على رقم.

- **Linux وKDE**: انقر بزر الفأرة الأيمن، **مشاركة → الرفع إلى KeptBox**. فعّل **الإعدادات → Show in Dolphin** أولًا، وسجّل الخروج ثم الدخول مرة واحدة. في Thunar تكون ضمن **Send To**، وفي Nemo في قائمة النقر بزر الفأرة الأيمن، وفي Files في GNOME ضمن **Scripts**.
- **Mac**: انقر بزر الفأرة الأيمن، **مشاركة → KeptBox**. فعّل **الإعدادات → KeptBox in the Share menu** أولًا.
- **Windows**: انقر بزر الفأرة الأيمن، **Send to → KeptBox**. على Windows 11 تكون ضمن **Show more options**.

## إصدارات جديدة {#new-versions}

مرة واحدة يوميًا، يبحث KeptBox على GitHub عن إصدار جديد ويعرضه في نافذته. يمكنك إيقاف ذلك من الإعدادات، أو النقر على <strong>Look now</strong> هناك. لا يُثبَّت أي شيء تلقائيًا:

- يُستبدل AppImage عند النقر على <strong>Install</strong> بعد التحقق من توقيعه. ثم انقر على <strong>Start again</strong>. يمكن لبرنامج AppImageUpdate والبرامج المشابهة تحديثه أيضًا، وتنزيل الأجزاء التي تغيّرت فقط.
- تصل حزمة Linux مع تحديثات نظامك إذا أضفت [المستودع](#repository).
- على Windows وMac وبالنسبة إلى حزمة دون المستودع، يفتح <strong>Download</strong> صفحة الإصدار. ثبّت الإصدار الجديد كما ثبّت الأول.

## إزالته {#remove-it}

على Windows: **Settings ← Apps ← Installed apps ← KeptBox ← Uninstall**.

على Mac: أوقف **Start with the computer** و**Show like a disk** في الإعدادات، وأغلق KeptBox من شريط القوائم، وانقله من Applications إلى سلة المهملات.

على Linux: `sudo apt remove keptbox-desktop`، `sudo dnf remove keptbox-desktop`، `sudo zypper remove keptbox-desktop` أو `sudo pacman -R keptbox-desktop`. احذف ملف AppImage. تبقى مجلداتك المتزامنة كما هي، على الحاسوب وعلى الخادم. توجد الإعدادات في `~/.config/KeptBox`، وعلى Windows في `%AppData%\KeptBox`، وعلى Mac في `~/Library/Application Support/KeptBox`.
