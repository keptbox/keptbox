---
description: "حافظ على المجلدات في حاسوبك الذي يعمل بنظام Windows أو macOS أو Linux مطابقة لمجلدات خادم KeptBox: ثبّت برنامج سطح المكتب، واختر المجلدات، والملفات عند الطلب."
---

# على حاسوبك

يحافظ برنامج سطح المكتب على تطابق المجلدات في حاسوبك مع تلك الموجودة على خادمك، في الاتجاهين. وهو لنظامَي Windows وLinux، على أجهزة الحاسوب المزودة بمعالج Intel أو AMD، ولأجهزة Mac. ويتوفر أيضًا تطبيق الويب، وملفاتك على شكل [محرك أقراص شبكة](/use/webdav).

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
3. افتح **System Settings ← Privacy & Security**، وانزل إلى *"KeptBox" was blocked* ثم انقر على **Open Anyway**. هذا مطلوب مرة واحدة فقط.

## التثبيت على Linux {#install-it}

| نظامك | الملف | الطريقة |
|---|---|---|
| أي Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | اجعله قابلًا للتنفيذ ثم افتحه |
| Debian 12 وUbuntu 22.04 وMint 21 وما بعدها | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora وRHEL 9 وما بعدها | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch وManjaro وEndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

<strong>AppImage</strong> هو ملف واحد يعمل دون تثبيت. ضعه في مكان يمكن أن يبقى فيه، مثل مجلد <em>Applications</em> في مجلدك الرئيسي. انقر عليه بزر الفأرة الأيمن، وافتح خصائصه، واسمح بتشغيله كبرنامج (أو استخدم `chmod +x KeptBox-x86_64.AppImage`)، ثم انقر عليه نقرًا مزدوجًا. يضيف نفسه إلى القائمة. هل تظهر رسالة تفيد بأن FUSE مفقود؟ ثبّت `fuse3` أو شغّله باستخدام `--appimage-extract-and-run`.

## البدء {#start}

1. افتح KeptBox وسجّل الدخول بعنوان خادمك وحسابك.
2. اختر ما تريد مزامنته: كل ملفاتك، أو بعض المجلدات.
3. أغلق النافذة. يواصل KeptBox العمل في منطقة الإشعارات بجانب الساعة (وعلى Mac في شريط القوائم). ومن الآن يبدأ مع الحاسوب؛ يمكنك إيقاف ذلك من الإعدادات.

**لديك أكثر من قرص على الخادم؟** اختر ضمن **Disk on the server** أين يذهب المجلد. وما دام القرص غير متصل، ينتظر مجلده، ولا يُحذف أي شيء على أي من الطرفين.

ما تغيّره على الحاسوب يظهر على الخادم بعد نحو ثانيتين، والعكس بالعكس. ضمن <strong>Folders</strong> يمكنك استبعاد المجلدات الفرعية: فهي تبقى على الخادم ولا تشغل مساحة هنا.

تعرض <strong>Files on demand</strong> (Linux) كل الملفات وتنزّل الملف عند فتحه. وتحتاج إلى `fuse3`. فعّلها عند إضافة مجلد، أو لاحقًا ضمن <strong>Folders</strong>.

## سطح المكتب والمستندات والصور {#own-folders}

يُبقي خيار **Back up this computer**، في الصفحة الأولى وضمن <strong>Folders</strong>، هذه المجلدات الثلاثة على خادمك دفعة واحدة. تبقى في مكانها. وعلى الخادم توضع في مجلد باسم الحاسوب. وتُستبعد المجلدات التي يحتفظ بها OneDrive، وكذلك مكتبات Photos وMusic وTV على Mac.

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
- على Windows وMac وبالنسبة إلى حزمة، يفتح <strong>Download</strong> صفحة الإصدار. ثبّت الإصدار الجديد كما ثبّت الأول.

## إزالته {#remove-it}

على Windows: **Settings ← Apps ← Installed apps ← KeptBox ← Uninstall**.

على Mac: أوقف **Start with the computer** و**Show like a disk** في الإعدادات، وأغلق KeptBox من شريط القوائم، وانقله من Applications إلى سلة المهملات.

على Linux: `sudo apt remove keptbox-desktop`، `sudo dnf remove keptbox-desktop`، `sudo zypper remove keptbox-desktop` أو `sudo pacman -R keptbox-desktop`. احذف ملف AppImage. تبقى مجلداتك المتزامنة كما هي، على الحاسوب وعلى الخادم. توجد الإعدادات في `~/.config/KeptBox`، وعلى Windows في `%AppData%\KeptBox`، وعلى Mac في `~/Library/Application Support/KeptBox`.
