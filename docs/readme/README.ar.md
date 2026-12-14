<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="شعار KeptBox">

# KeptBox

### ملفاتك، في منزلك.

موطن سريع وخاص ومستضاف ذاتيًا لملفاتك وصورك:<br>
تطبيق ويب وتطبيق Android، وخادم صغير واحد تملكه أنت.

[![أحدث إصدار](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![الترخيص: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![الخادم: Go](https://img.shields.io/badge/server-Go-00add8)
![التطبيقات: الويب · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![رعاية المشروع](https://img.shields.io/badge/sponsor-♥-db61a2)](#ادعم-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
**العربية**

*هذه ترجمة؛ وملف README الإنجليزي هو المرجع.*

**[التوثيق](https://keptbox.github.io/keptbox/ar/)** ·
[ابدأ الآن](#ابدأ-في-دقيقة) ·
[المزايا](#ما-الذي-تحصل-عليه) ·
[التطبيقات](#التطبيقات) ·
[الأمان](#أمان-يمكنك-التحقق-منه) ·
[خارطة الطريق](#ما-القادم) ·
[الدعم](#ادعم-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="الملفات والمجلدات في تطبيق الويب">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="مستند Word مفتوح في المتصفح"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="البحث بالاسم وداخل المستندات"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="رابط مشاركة بكلمة مرور وتاريخ انتهاء"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="الخزنة، التي لا يستطيع الخادم قراءتها"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="التراجع الزمني: ملفاتك كما كانت"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="صفحة الصور في تطبيق KeptBox للويب: خط زمني لصور عائلة مرتبة حسب التاريخ"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="الصور على الخريطة"></td>
    <td><img src="../../docs/assets/music.jpg" alt="تشغيل الموسيقى في المتصفح"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="الأشخاص والأقراص والنسخ الاحتياطي"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="الصفحة الرئيسية لتطبيق Android: المساحة المتوفرة وأحدث الصور والملفات">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="ملفاتي على الهاتف">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="صفحة النسخ الاحتياطي في التطبيق">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="صفحة الصور في تطبيق Android">
</p>

<p align="center"><sub>مكتبة لعائلة افتراضية. الصور من Unsplash (انظر <a href="#شكر-وتقدير">شكر وتقدير</a>).</sub></p>

---

يحفظ KeptBox ملفاتك وصورك في منزلك: ملفاتك على قرصك الخاص، وصورك منسوخة احتياطيًا من هاتفك، ومشاركة سهلة مع العائلة، دون أي وسيط بينكم. بلا إعلانات، بلا تتبع، وبلا حساب لدينا.

صُمم ليعمل على الجهاز الصغير أسفل التلفاز: **برنامج واحد، بلا خادم قواعد بيانات، بلا Redis، بلا cron**. يكفي جهاز Raspberry Pi 4 أو خادم VPS بذاكرة 1 GB.

## لماذا KeptBox

| | |
|---|---|
| 🗂️ **ملفاتك تبقى ملفات عادية** | كل ملف هو ملف عادي على قرصك. حتى لو توقفت عن استخدام KeptBox، تبقى مجلداتك كما هي. انسخ الملفات إليه عبر مدير الملفات أو rsync أو SMB، وستظهر خلال ثوانٍ. |
| ⚡ **برنامج واحد صغير** | ملف تنفيذي واحد بلغة Go يضم تطبيق الويب بداخله. لا شيء آخر لتثبيته أو تحديثه أو إبقائه قيد التشغيل. |
| 🛡️ **ترقيات لا تضر ببياناتك** | ينسخ كل إصدار جديد قاعدة البيانات قبل تعديلها، ويرقّي من أي إصدار سابق، ويرفض المساس بقاعدة بيانات من إصدار أحدث. مُختبر على مجلدات بيانات خلّفتها إصدارات قديمة حقيقية. |
| 🗑️ **لا شيء يُحذف بصمت** | كل شيء ينتقل إلى سلة المهملات، وتُحفظ الإصدارات القديمة، ويمكن إرجاع أي مجلد إلى حالته في أي تاريخ. القرص غير الموصول لا يُفسَّر أبدًا على أن «كل شيء قد حُذف». |
| 🔄 **مزامنة متقنة** | معرّفات ثابتة للملفات، ومراجعات، وسجل تغييرات على الخادم. تُتبع عمليات إعادة التسمية، ويُحتفظ بكلتا النسختين عند التعارض، وتُستأنف عمليات الرفع المتقطعة. |
| 🔒 **خصوصية منذ التصميم** | مفاتيح المرور (Passkeys)، تسجيل الدخول بخطوتين، خزنة مشفرة لا يستطيع الخادم قراءتها، وروابط مشاركة بكلمات مرور وتواريخ انتهاء. |

## ما الذي تحصل عليه

**الملفات**: مجلدات، رفع قابل للاستئناف لأي حجم، سلة مهملات، إصدارات سابقة، العودة إلى تاريخ محدد، مفضلة، بحث بالاسم وداخل المستندات، ومعاينات للصور والفيديو والصوت وملفات PDF والنصوص والأرشيفات وملفات Word وExcel وPowerPoint، مباشرة في المتصفح.

**الصور**: خط زمني حسب التاريخ، خريطة، ألبومات مشتركة مع الآخرين، والتعرف على الأشخاص في صورك وتجميعهم على خادمك الخاص.

**النسخ الاحتياطي للهاتف**: الكاميرا وأي مجلد تختاره (بما في ذلك WhatsApp)، في الخلفية، مع الحفاظ على ألبومات الهاتف كألبومات.

**المشاركة**: روابط بكلمة مرور وتاريخ انتهاء، مجلدات مشتركة مع حسابات أخرى، وألبومات.

**لمدير العائلة**: حسابات بحدود تخزين، عدة أقراص (مشتركة، أو قرص لكل شخص)، نسخ احتياطي مشفر إلى قرص ثانٍ، SQLite أو PostgreSQL (والتي يستطيع KeptBox إعدادها وتشغيلها بنفسه)، WebDAV لأي مدير ملفات وrclone، واستيراد من Google Takeout وDropbox وImmich وخوادم WebDAV الأخرى.

**اللغات**: الإنجليزية والتركية، بالإضافة إلى العربية والصينية والفرنسية والألمانية واليابانية والبرتغالية والروسية والإسبانية (مترجمة آليًا). [ساعد في تصحيح إحداها](https://keptbox.github.io/keptbox/ar/about/translating)، أو أضف لغتك.

## ابدأ في دقيقة

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

افتح `http://<your server>:8080` وأنشئ حساب المدير. ستُحفظ ملفاتك في `./data/files/<username>/`.

للوصول من خارج منزلك عبر HTTPS: استخدم Tailscale (الأبسط)، أو Cloudflare Tunnel، أو Caddy، أو nginx، ولكل منها إعداد مُختبر. يغطي **[التوثيق](https://keptbox.github.io/keptbox/ar/)** هذه الخيارات، وكل ميزة، والنسخ الاحتياطي، والتحديثات، واستكشاف الأخطاء وإصلاحها. [دليل التثبيت](../../docs/install.md) متاح أيضًا هنا كصفحة واحدة.

## التطبيقات

| | |
|---|---|
| **الويب** | كل شيء، في أي متصفح. يأتي مدمجًا مع الخادم. |
| **Android** | الملفات والصور والنسخ الاحتياطي والملفات دون اتصال والخزنة والمشاركة. يتوفر ملف APK في صفحة [الإصدارات](https://github.com/keptbox/keptbox/releases/latest)، ويحافظ Obtainium على تحديثه. قادم قريبًا إلى Google Play وF-Droid. |
| **سطح المكتب** *(قريبًا)* | مجلدات متطابقة بين حاسوبك وخادمك في كلا الاتجاهين. تُختبر حاليًا نسخة معاينة لنظام Linux، مع إظهار Dolphin حالة الحفظ لكل ملف؛ ويلي ذلك Windows وmacOS. انظر [ما القادم](#ما-القادم). |
| **iOS** | قيد التطوير. |
| **أي جهاز آخر** | WebDAV: مستكشف ملفات Windows (Windows Explorer)، وFinder على macOS، وDolphin، وNautilus، وrclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="احصل عليه من GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="احصل عليه من Obtainium" height="40"></a>
</p>

يُعلمك التطبيق والخادم عند توفر إصدار جديد، ولا يثقان إلا بالإصدارات الموقعة بمفتاح KeptBox. التحديث يتم بأمر واحد، أو بزر واحد في لوحة الإدارة حيث يمكن لـ KeptBox أن يستبدل برنامجه الخاص.

## أمان يمكنك التحقق منه

يحفظ خادم الملفات أغلى ما لدى الناس، ولذلك فإن كل ما يستند إليه ما سبق موجود في هذا المستودع للقراءة والتشغيل:

- **أكثر من 2,000 اختبار آلي، تُشغّل قبل كل إيداع (commit).** 889 اختبارًا بلغة Go للخادم (تُعاد المجموعة كاملة مرة ثانية مقابل PostgreSQL)، و269 اختبار متصفح تتفاعل مع تطبيق الويب الفعلي، و892 اختبارًا لتطبيق Android. لا يُدمج أي تغيير إلا بعد اجتيازها جميعًا.
- **اختبارات يجري اختبارها.** يُعطَّل الكود الذي يحمي الملفات والحسابات والمشاركات عمدًا، قاعدةً تلو الأخرى، لإثبات فشل الاختبار عندما ينبغي له ذلك: أكثر من مئة فحص طفري حتى الآن، كل منها موثّق بما عطّله.
- **مُختبر بالهجوم، لا بالتجربة فقط.** تسجيل الدخول، وروابط المشاركة، والرفع عبر الروابط، والخزنة، وكل ما يقرأ ملفات من غرباء، جميعها لها اختبارات تحاول اختراقها، ومراجعات مكتوبة: [المشاركة](../../docs/reviews/2026-11-sharing-review.md)، [الخزنة](../../docs/reviews/2026-11-vault-review.md)، [الكود المصدري بالكامل، قبل الإصدار الأول](../../docs/reviews/2026-12-before-release.md).
- **كل قرار موثّق.** يوضح 62 من [سجلات القرارات المعمارية](../../docs/adr/) ما تم اختياره وما تكلفته.
- **الأخطاء موثّقة أيضًا.** [دروس الأمان](../../docs/security-lessons.md) و[نموذج التهديدات](../../docs/threat-model.md).
- **الإبلاغ عن ثغرة:** انظر [SECURITY.md](../../SECURITY.md).

الإصدار 0.9 هو أول إصدار عام، بعد استخدام يومي على خادم منزلي حقيقي. لم يُجرَ تدقيق خارجي بعد وهو مدرج في القائمة أدناه. احتفظ بنسخة احتياطية، كما هو الحال مع أي تخزين: يصنع KeptBox نسخة كل ليلة إذا منحته مكانًا.

**هل هناك شيء غير صحيح، أو مفقود؟** [أبلغ عن مشكلة](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) أو
[اقترح فكرة](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). يُقرأ كل بلاغ.

## ما القادم

- **تطبيق سطح المكتب**: خروج عميل Linux من مرحلة الاختبار، مع ميزة الملفات عند الطلب (كل ما على الخادم ظاهر على حاسوبك ويُنزّل عند فتحه)؛ ثم Windows وmacOS
- **تطبيق iOS**
- **KeptNotes**: ملاحظات تُحفظ كملفات Markdown عادية في مجلداتك، فيعمل عليها البحث والمشاركة والنسخ الاحتياطي والخزنة أيضًا
- إصدار تطبيق Android على **Google Play**
- **تدقيق أمني خارجي**
- تحرير مستندات Office في المتصفح، كتكامل اختياري

بالترتيب، وكيف يمكنك إبداء رأيك: [خارطة الطريق](https://keptbox.github.io/keptbox/ar/about/roadmap).

## طريقة البناء

KeptBox هو عمل جماعي بين مهندس برمجيات واحد وClaude، وهو ذكاء اصطناعي. يقرر المهندس ما يكون عليه KeptBox وكيف ينبغي أن يكون إحساس استخدامه، ويشغّله يوميًا على خادم منزلي حقيقي وهواتف حقيقية، ويجرّب كل بناء، ويرسل ملاحظاته عمّا ليس جيدًا بما يكفي. يكتب Claude معظم الكود. مئات الجولات من ذلك، لا مطالبة واحدة، هي التي أوصلته إلى هنا. وما يجعله آمنًا هو البوابة التي يمر بها كل تغيير، بغض النظر عمن كتبه: مجموعة الاختبارات الكاملة أعلاه، وفحوصات الطفرات، وسبب مكتوب لكل قرار ([ADRs](../../docs/adr/)). لا تأخذ كلامنا على علاته: الاختبارات والمراجعات وسجلات القرارات كلها هنا لتقرأها وتشغلها بنفسك.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

يتطلب البناء من المصدر Go 1.27+ وNode.js 24+ وpnpm: الأمر `make build` يُنتج `./bin/kept`، والأمر `tools/check.sh` يشغّل جميع الفحوصات. انظر [CONTRIBUTING.md](../../CONTRIBUTING.md).

## ادعم KeptBox

KeptBox مجاني ومفتوح المصدر، وسيبقى كذلك: لن تكون المزايا التي يحتاجها الناس مدفوعة أبدًا، ولن تنتقل أي ميزة مجانية خلف جدار دفع. بلا إعلانات، بلا تتبع، وبلا مستثمرين: يموّله الأشخاص الذين يستخدمونه. إذا وجدته مفيدًا، يمكنك مساعدته على الاستمرار:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="اشترِ لي قهوة" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

العملات الرقمية، وفيما تُنفق المساهمات: [docs/funding.md](../../docs/funding.md). لا تثق إلا بالعناوين الواردة في ذلك الملف داخل هذا المستودع.

## الترخيص

- الكود: [GNU AGPL v3](../../LICENSE). استخدمه وعدّله واستضفه بحرية. وإذا وزعته أو قدمته كخدمة شبكية، فانشر تعديلاتك تحت الرخصة نفسها.
- اسم KeptBox وشعاره علامتان تجاريتان، ولا تشملهما رخصة الكود: [TRADEMARK.md](../../TRADEMARK.md).
- تُقبل المساهمات بموجب [اتفاقية ترخيص المساهمين](../../CLA.md).

## شكر وتقدير

الصور المستخدمة في لقطات الشاشة والفيديو الترويجي التقطها مصورون على [Unsplash](https://unsplash.com)، وتُعرض عبر [Lorem Picsum](https://picsum.photos). وأسماء المصورين لكل صورة مدرجة عبر [promo/dataset/photos.py](../../promo/dataset/photos.py) في ملف `credits.txt` الذي يولّده. ولمعرفة كيف صُنع الفيديو: [promo/README.md](../../promo/README.md).
شكرًا لكم، وشكرًا للمشاريع مفتوحة المصدر التي يقوم عليها KeptBox: Go وSQLite وPostgreSQL وSvelte وFlutter والمكتبات المدرجة في `go.mod` و`package.json` و`pubspec.yaml`.
