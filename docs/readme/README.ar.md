<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="شعار KeptBox">

# KeptBox

### ملفاتك، في منزلك.

سحابتك الخاصة لملفاتك وصورك وموسيقاك والنسخ الاحتياطي لهاتفك.<br>
خادم صغير واحد على حاسوب تملكه، مع تطبيقات للويب وAndroid وWindows وmacOS وLinux.<br>
مجاني ومفتوح المصدر.

[![أحدث إصدار](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![الترخيص: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![الخادم: Go](https://img.shields.io/badge/server-Go-00add8)
![التطبيقات: ويب · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![الدعم](https://img.shields.io/badge/sponsor-♥-db61a2)](#ادعم-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
**العربية**

*هذه ترجمة؛ ملف README الإنجليزي هو المرجع.*

**[التوثيق](https://keptbox.github.io/keptbox/ar/)** ·
[البدء السريع](#ابدأ-في-دقيقة) ·
[الميزات](#ما-الذي-تحصل-عليه) ·
[التطبيقات](#التطبيقات) ·
[الأمان](#أمان-يمكنك-التحقق-منه) ·
[خارطة الطريق](#ما-القادم) ·
[الدعم](#ادعم-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="الملفات والمجلدات في تطبيق الويب">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>من الذاكرة وقت الخمول</td>
    <td align="center"><b>برنامج 1</b><br>دون قاعدة بيانات لإعدادها</td>
    <td align="center"><b>10 لغات</b><br>ونرحب بلغتك أيضًا</td>
    <td align="center"><b>أكثر من 3,800 اختبار</b><br>قبل كل تعديل</td>
    <td align="center"><b>0</b><br>إعلانات أو متتبعات أو خطط مدفوعة</td>
  </tr>
</table>

## لماذا KeptBox

- 📱 **هاتفك ينسخ نفسه احتياطيًا تلقائيًا.** الكاميرا، وWhatsApp، وأي مجلد تختاره، في الخلفية، مباشرة إلى قرصك الخاص.
- 🖼️ **يسهل العثور على أي صورة.** خط زمني، والأشخاص الظاهرون في الصور، وخريطة، وألبومات، وذكريات، وبحث بالكلمات المكتوبة في الصور.
- 💻 **وحاسوبك أيضًا.** برنامج لأنظمة Windows وmacOS وLinux يزامن المجلدات بين الحاسوب والخادم أو يكتفي بنسخها احتياطيًا.
- 🗂️ **تبقى ملفاتك ملفات عادية.** مجلدات اعتيادية على قرصك، متاحة لأي برنامج. حتى لو توقفت عن استخدام KeptBox، سيبقى كل شيء في مكانه.
- 🪶 **خفيف بما يكفي لحاسوب قديم.** نحو 60 MB من الذاكرة وقت الخمول. يكفيك جهاز Raspberry Pi 4 أو خادم بذاكرة 1 GB.
- ⏪ **حذفت شيئًا بالخطأ؟ تراجع بسهولة.** سلة المهملات، والإصدارات السابقة، وميزة Rewind التي تعيد مجلدًا كاملًا إلى حالته في تاريخ سابق.
- 🔒 **خصوصية حقيقية.** مفاتيح المرور (Passkeys)، وتسجيل الدخول بخطوتين، وخزنة مشفرة لا يستطيع حتى خادمك قراءتها.
- 👨‍👩‍👧 **مصمم لجميع أفراد العائلة.** حساب ومساحة تخزين مخصصة لكل فرد، ومجلدات وألبومات مشتركة، وروابط مشاركة بكلمة مرور وتاريخ انتهاء.
- 🚚 **الانتقال إليه سهل.** انقل كل بياناتك من Nextcloud أو ownCloud أو Immich أو Dropbox أو Google Takeout أو جهاز NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="صفحة الصور في تطبيق KeptBox للويب: خط زمني لصور عائلة مرتبة حسب التاريخ"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="صور موزعة على الخريطة"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="ملفاتي"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="رابط مشاركة بكلمة مرور وتاريخ انتهاء"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="ميزة Rewind: ملفاتك كما كانت"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="الخزنة التي لا يستطيع الخادم قراءتها"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="الصفحة الرئيسية لتطبيق Android: المساحة المتاحة وأحدث الصور والملفات">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="ملفاتي على الهاتف">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="صفحة النسخ الاحتياطي في التطبيق">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="الصور في تطبيق Android">
</p>

<p align="center"><sub>مكتبة لعائلة افتراضية. الصور من Unsplash (انظر <a href="#شكر-وتقدير">شكر وتقدير</a>).</sub></p>

## ابدأ في دقيقة

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

افتح `http://<your server>:8080` وأنشئ حسابك. هذا كل شيء: ستجد ملفاتك في `./data/files/<username>/`.

ليس لديك Docker، أو تريد الوصول إليه من خارج منزلك؟ يشرح **[التوثيق](https://keptbox.github.io/keptbox/ar/)** كل طريقة خطوة بخطوة.

## ما الذي تحصل عليه

| | |
|---|---|
| **الصور والفيديوهات** | خط زمني حسب اليوم والشهر والسنة، والأشخاص الظاهرون في الصور، وخريطة، وألبومات، وذكريات في مثل هذا اليوم من أعوام سابقة، وصور متحركة، وعرض شرائح، وتدوير واقتصاص. يجد البحث الكلمات المكتوبة في الصور. يتعرّف خادمك نفسه على الوجوه والكلمات إذا فعّلت هذه الميزة (تحتاج إلى ذاكرة إضافية). |
| **التنظيف** | صور متشابهة جدًا، وصور غير واضحة، ولقطات شاشة، وملفات متطابقة، وأكبر الملفات وأقدمها. أنت تختار ما تحذفه. |
| **النسخ الاحتياطي للهاتف** | تُرسل الصور والفيديوهات الجديدة وأي مجلد تختاره في الخلفية، مرة واحدة، ويُستأنف الرفع إذا انقطع. يمكنك اختيار «Wi-Fi فقط»، وتحديد استهلاك بيانات الهاتف، وترتيب المجلدات حسب الألبوم أو التاريخ. تتيح لك ميزة «تحرير مساحة» حذف الصور من الهاتف بعد مقارنة نسخته بنسخة الخادم. |
| **الملفات** | رفع ملفات بأي حجم مع إمكانية الاستئناف، والبحث بالاسم وداخل المستندات، والمفضلة. تُفتح ملفات PDF وWord وExcel وPowerPoint والفيديو والموسيقى وملفات Markdown والأرشيفات والنماذج ثلاثية الأبعاد مباشرة في المتصفح. |
| **الحواسيب** | مزامنة المجلدات على Windows وmacOS وLinux أو نسخها احتياطيًا فقط، مع أيقونات تبيّن حالة الملفات. وعلى Linux تتوفر أيضًا الملفات عند الطلب. ولغيرها من الأنظمة يمكنك استخدام WebDAV. |
| **الموسيقى** | أغانيك حسب الألبوم والفنان والمجلد، مع صور الأغلفة وقائمة انتظار ومؤقت للنوم، وأغانٍ تحفظها على الهاتف للاستماع دون اتصال. |
| **المشاركة** | روابط بكلمة مرور وتاريخ انتهاء وحدّ لعدد مرات التنزيل، وروابط تتيح للآخرين رفع الملفات، ومجلدات وألبومات تشاركها مع مستخدمي خادمك. |
| **الخصوصية** | خزنة مشفّرة، ومجلد مقفل، ومفاتيح المرور، وتسجيل الدخول بخطوتين، وكلمة مرور تطبيق لكل برنامج. |
| **تراجع** | سلة المهملات والإصدارات القديمة وميزة «إرجاع» لمجلد كامل. |
| **التشغيل والإدارة** | حساب وحدّ لمساحة التخزين لكل شخص، وعدة أقراص (حتى لو كانت عليها ملفات من قبل)، ونسخة احتياطية كل ليلة على قرص آخر أو نسخة مشفّرة في السحابة، وتحديثات موقّعة. قاعدة بيانات SQLite مدمجة، أو PostgreSQL إن رغبت. |

القائمة الكاملة مع صفحة لكل ميزة: **[كل ما يقدّمه KeptBox](https://keptbox.github.io/keptbox/start/features)**.

## التطبيقات

أحدث إصدار هو **0.10.10** ([ما الجديد](../releases/0.10.10.md)).

| | |
|---|---|
| **الويب** | كل الميزات، في أي متصفح. يأتي مدمجًا مع الخادم. |
| **Android** | يتوفر ملف APK في صفحة [الإصدارات](https://github.com/keptbox/keptbox/releases/latest)، ويحافظ Obtainium على تحديثه باستمرار. سيتوفر قريبًا على F-Droid وGoogle Play. |
| **Linux** | يحافظ على تطابق المجلدات على حاسوبك، أو ينسخها احتياطيًا فقط، مع ملفات عند الطلب: AppImage و.deb و.rpm وArch في صفحة [الإصدارات](https://github.com/keptbox/keptbox/releases/latest). [طريقة التثبيت](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | برنامج المزامنة والنسخ الاحتياطي لنظام Windows 10 وما بعده، مع أيقونات الحالة على ملفاتك: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | برنامج المزامنة والنسخ الاحتياطي لنظام macOS 13 وما بعده، لأجهزة Apple وIntel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone وiPad** | تطبيق الويب في المتصفح. ويجري تطوير تطبيق خاص بهما. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="احصل عليه من GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="احصل عليه من Obtainium" height="40"></a>
</p>

## أمان يمكنك التحقق منه

- **أكثر من 3,800 اختبار آلي** للخادم وتطبيق الويب وتطبيق Android تُجرى قبل دمج أي تعديل.
- **الاختبارات نفسها خاضعة للاختبار.** يُعطَّل الكود الذي يحمي الملفات والحسابات والمشاركات عمدًا للتأكد من أن الاختبارات تكتشف الخلل.
- **نهاجم النظام بأنفسنا.** يضم تسجيل الدخول وروابط المشاركة وعمليات الرفع والخزنة اختبارات تحاول اختراقها، وتوثق [المراجعات المكتوبة](../../docs/reviews/) ما اكتُشف وما أُصلح.
- **التحديثات موقّعة،** وتأخذ نسخة من قاعدة البيانات أولًا، ولا تمس أبدًا قاعدة بيانات من إصدار أحدث.
- **لا شيء مخفيًا.** يتوفر [نموذج التهديدات](../../docs/threat-model.md) و[الدروس المستفادة من اختراقات الآخرين](../../docs/security-lessons.md) و[مبررات كل قرار تصميمي](../../docs/adr/) داخل هذا المستودع.

احتفظ بنسخة ثانية كما تفعل مع أي وسيلة تخزين. ينشئ KeptBox نسخة احتياطية كل ليلة إذا وفّرت له مكانًا لها. هل اكتشفت ثغرة؟ راجع [SECURITY.md](../../SECURITY.md).

## ساعد KeptBox ليتحدث لغتك

يتحدث KeptBox الإنجليزية، والتركية، والعربية، والصينية، والفرنسية، والألمانية، واليابانية، والبرتغالية، والروسية، والإسبانية. تُرجمت ثمانٍ من هذه اللغات آليًا، لذلك سيلاحظ المتحدث الأصلي فورًا ما يمكن تحسين صياغته. **لا تحتاج لأن تكون مبرمجًا:** [إليك كيفية تصحيح عبارة أو إضافة لغتك](https://keptbox.github.io/keptbox/ar/about/translating).

هل هناك شيء لا يعمل، أو ميزة ناقصة؟ [أبلغ عن مشكلة](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) أو [اقترح فكرة](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). تُقرأ كل البلاغات.

## ما القادم

ملفات عند الطلب على Windows · تطبيق iOS · التوفر على F-Droid وGoogle Play · تدقيق أمني خارجي · ملاحظات محفوظة كملفات عادية. للاطلاع على الترتيب وكيفية المشاركة برأيك: [خارطة الطريق](https://keptbox.github.io/keptbox/ar/about/roadmap).

## من يقف وراءه

مهندس برمجيات أول يحدد ما يجب أن يكون عليه KeptBox وكيف ينبغي أن تكون تجربة استخدامه، ويشغّله يوميًا على خادم منزلي حقيقي وهواتف حقيقية. وكل تعديل يمر بنفس الاختبارات والمراجعات، وكلها متاحة هنا للقراءة والتشغيل.

هل تريد بناءه بنفسك؟ مع Go 1.27+ وNode.js 24+ وpnpm، يمنحك الأمر `make build` الملف `./bin/kept`. للمساهمة في تعديله: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## ادعم KeptBox

سيبقى KeptBox مجانيًا دائمًا: لا خطط مدفوعة، لا إعلانات، لا مستثمرين. إذا وجدته مفيدًا لك، يمكنك المساعدة في استمراره:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="اشترِ لي قهوة" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="العملات الرقمية" height="36"></a>
</p>

لا تثق إلا بوسائل الدفع المدرجة في [docs/funding.md](../../docs/funding.md) في هذا المستودع.

## الترخيص

- الكود: [GNU AGPL v3](../../LICENSE). استخدمه وعدّله واستضفه بحرية. وإذا وزّعته أو قدّمته كخدمة عبر الشبكة، فانشر تعديلاتك تحت الترخيص نفسه.
- اسم KeptBox وشعاره علامتان تجاريتان، ولا يشملهما ترخيص الكود: [TRADEMARK.md](../../TRADEMARK.md).
- تُقبل المساهمات بموجب [اتفاقية ترخيص المساهمين](../../CLA.md).

## شكر وتقدير

الصور الظاهرة في لقطات الشاشة والفيديو الترويجي من تصوير مصورين على [Unsplash](https://unsplash.com)، وتُعرض عبر [Lorem Picsum](https://picsum.photos). ويُسرد اسم مصور كل صورة عبر [promo/dataset/photos.py](../../promo/dataset/photos.py) في ملف `credits.txt` الذي يُنشئه. كيفية صناعة الفيديو: [promo/README.md](../../promo/README.md). شكرًا لهم، وشكرًا للمشاريع مفتوحة المصدر التي بُني عليها KeptBox: Go وSQLite وPostgreSQL وSvelte وFlutter والمكتبات المدرجة في `go.mod` و`package.json` و`pubspec.yaml`.
