---
layout: home
title: ملفاتك وصورك على خادمك الخاص
titleTemplate: KeptBox
description: "KeptBox بيت مجاني ومفتوح المصدر لملفاتك وصورك تستضيفه بنفسك: خادم صغير واحد تملكه، وتطبيق ويب، وتطبيق Android للنسخ الاحتياطي للصور، وبرامج لأنظمة Windows وmacOS وLinux. بديل لـ Nextcloud إذا كان كل ما تحتاجه هو إدارة ملفاتك وصورك."
home:
  badge: مجاني ومفتوح المصدر
  title: ملفاتك،
  accent: في بيتك.
  lead: كل ملفاتك وصورك على خادم صغير تملكه. تصفّحها على الويب وعلى هاتفك وحاسوبك، وشاركها مع من تختار.
  actions:
    - icon: download
      text: ابدأ الآن
      link: /ar/start/docker
    - icon: smartphone
      text: تطبيق Android
      link: /ar/download
    - icon: sparkles
      text: دع الذكاء الاصطناعي يساعدك في الإعداد
      link: /ar/start/ai
  webAlt: صفحة ملفاتي في تطبيق الويب
  phoneAlt: الصفحة الرئيسية في تطبيق Android
  facts:
    - icon: scale
      text: مفتوح المصدر، ومجاني للأبد
    - icon: eye-off
      text: بلا إعلانات ولا تتبع
    - icon: folder
      text: ملفات عادية على قرصك
    - icon: cpu
      text: يعمل على Raspberry Pi
  featuresTitle: كل شيء في مكان واحد، والمكان لك
  features:
    - icon: camera
      title: صورك في أمان فور التقاطها
      text: ينسخ تطبيق Android الكاميرا والمجلدات التي تختارها احتياطيًا، حتى وهو مغلق.
      link: /ar/use/phone-backup
    - icon: image
      title: كل صورة، يسهل العثور عليها
      text: حسب اليوم، وعلى الخريطة، وفي ألبومات، وحسب الأشخاص الظاهرين فيها والكلمات المكتوبة فيها.
      link: /ar/use/photos
    - icon: monitor
      title: على حاسوبك أيضًا
      text: برنامج لأنظمة Windows وmacOS وLinux يزامن مجلداتك مع الخادم أو يكتفي بنسخها احتياطيًا.
      link: /ar/use/computer
    - icon: undo-2
      title: الأخطاء يمكن التراجع عنها
      text: سلة المهملات، والنسخ القديمة، وميزة التراجع الزمني التي تعيد مجلدًا كاملًا كما كان.
      link: /ar/use/undo
    - icon: users
      title: مصمم للعائلة
      text: حساب لكل شخص، ومجلدات وألبومات للمشاركة، وروابط لكل من سواهم.
      link: /ar/use/sharing
    - icon: lock
      title: خزنة لما هو خاص جدًا
      text: تُشفَّر على جهازك قبل إرسالها. حتى خادمك لا يستطيع قراءتها.
      link: /ar/use/vault
    - icon: disc-3
      title: موسيقاك أيضًا
      text: حسب الألبوم والفنان، مع صور الأغلفة وقائمة انتظار ومؤقت للنوم. على الويب والهاتف ودون اتصال.
      link: /ar/use/music
    - icon: package
      title: الانتقال سهل
      text: انقل ملفاتك من Nextcloud أو Immich أو Google Takeout أو Dropbox أو جهاز NAS، مع التواريخ والألبومات.
      link: /ar/use/bring-in
    - icon: hard-drive
      title: حر في المغادرة متى شئت
      text: كل ملف هو ملف عادي في مجلد عادي. لو توقفت عن استخدام KeptBox، سيبقى كل شيء كما هو.
      link: /ar/about/leaving
  film:
    title: KeptBox في 72 ثانية
    text: شاشات حقيقية، وعائلة متخيّلة.
    play: شاهد الفيلم
  screensTitle: ألقِ نظرة من الداخل
  android:
    title: على هاتفك، كأي تطبيق آخر
    text: مكتبتك كلها في جيبك، وكل صورة جديدة تصل إلى البيت قبلك.
    points:
      - ينسخ الكاميرا وWhatsApp وأي مجلد آخر احتياطيًا في الخلفية
      - يحتفظ بالملفات التي تختارها على الهاتف، لوقت انقطاع الاتصال
      - يفتح ببصمتك، إن أحببت
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: تنزيل لنظام Android
    how: طريقة التثبيت
    link: /ar/start/android
    scan: "على الحاسوب؟ امسح هذا الرمز بهاتفك."
    photosAlt: الصور في تطبيق Android
    backupAlt: صفحة النسخ الاحتياطي في التطبيق
  install:
    title: يعمل خلال دقائق معدودة
    text: "برنامج واحد، يضم تطبيق الويب وقاعدة البيانات بداخله. مع Docker، هذا كل ما يلزم:"
    copy: نسخ
    ways:
      - icon: container
        title: Docker
        text: الطريقة الأبسط، على أي خادم Linux.
        link: /ar/start/docker
      - icon: terminal
        title: Linux وRaspberry Pi
        text: ملف واحد وخدمة، بدون Docker.
        link: /ar/start/linux
      - icon: server
        title: CasaOS وغيرها
        text: من صفحة التطبيقات في خادمك المنزلي.
        link: /ar/start/home-server
      - icon: sparkles
        title: مع ذكاء اصطناعي بجانبك
        text: يسألك ويشرح لك ويرشدك خطوة بخطوة.
        link: /ar/start/ai
  trust:
    title: مبني لتأتمنه على ما يهمك
    text: مهندس برمجيات كبير واحد وذكاء اصطناعي يعملان كفريق. يُستخدم KeptBox كل يوم على خادم منزلي حقيقي وهواتف حقيقية، وكل ما يفعله متاح للقراءة والفحص.
    numbers:
      - number: "3,800+"
        text: اختبار آلي ينجح قبل كل تغيير
      - number: "2"
        text: تشغيلان كاملان لاختبارات الخادم، على SQLite وPostgreSQL
      - number: "110+"
        text: قرارًا مكتوبًا مع أسبابه
      - number: "0"
        text: إعلانات أو أدوات تتبع أو حسابات لدينا
  feedback:
    title: شيء لا يعمل كما ينبغي، أو ينقصه أمر ما؟
    text: أخبرنا. يتحسن KeptBox مع كل بلاغ، ولا تحتاج لأن تكون تقنيًا لتكتب واحدًا.
    actions:
      - icon: bug
        text: الإبلاغ عن مشكلة
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: اقتراح فكرة
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: ما القادم
        link: /ar/about/roadmap
  support:
    title: مجاني للجميع، ويستمر بدعم من يحبه
    text: بلا إعلانات وبلا مستثمرين. إن كان KeptBox مفيدًا لك، ساعده على الاستمرار. نجمة أو كلمة طيبة تصنع فرقًا أيضًا.
    actions:
      - icon: heart
        text: ادعم KeptBox
        link: /ar/about/support
      - icon: share-2
        text: أخبر صديقًا
        link: /ar/about/support#share-it
gallery:
  - name: my-files
    text: ملفاتي
  - name: phone-files
    text: ملفاتي على الهاتف
    phone: true
  - name: photos
    text: كل صورة، حسب يوم التقاطها
  - name: map
    text: الصور على الخريطة
  - name: share
    text: المشاركة عبر رابط أو مع أشخاص
  - name: phone-map
    text: الخريطة على الهاتف
    phone: true
  - name: rewind
    text: "التراجع الزمني: ملفاتك كما كانت"
  - name: search
    text: البحث، حتى داخل المستندات
  - name: vault
    text: الخزنة، التي لا يستطيع الخادم قراءتها
  - name: administration
    text: الأشخاص والأقراص والنسخ الاحتياطي
---
