---
description: ثبّت KeptBox على CasaOS وZimaOS وumbrelOS وPortainer وDockge وأنظمة خوادم منزلية أخرى.
---

# على خادم منزلي

توفّر لك أنظمة مثل CasaOS وZimaOS وumbrelOS صفحة لتطبيقات خادمك. وهي تشغّل تطبيقات Docker، لذا تستطيع تشغيل KeptBox.

## CasaOS وZimaOS {#casaos-and-zimaos}

1. افتح **App Store** ثم **Custom Install**، واضغط زر الاستيراد.
2. الصق هذا الملف في **Docker Compose** ثم أكّد:

<<< ../../../deploy/casaos/docker-compose.yml

3. ثبّته ثم افتح KeptBox من صفحة البدء.

ملفاتك في `/DATA/AppData/keptbox/data/files/<username>/`. وإذا أردت حفظها على قرص آخر، فغيّر ما قبل `:` في وحدة التخزين قبل التثبيت، مثلًا من `/DATA/AppData/keptbox/data` إلى `/mnt/hdd/keptbox`.

## umbrelOS {#umbrelos}

1. افتح **App Store**، ثم قائمة **⋯** واختر **Community App Stores**.
2. أضف هذا العنوان: `https://github.com/keptbox/umbrel-app-store`
3. افتح متجر KeptBox، وثبّت KeptBox، ثم أنشئ الحساب الأول.

تجد ملفاتك في مجلد بيانات التطبيق على جهاز Umbrel، ضمن `data/keptbox/files/<username>/`.

## Portainer وDockge وغيرهما {#portainer-dockge-and-others}

أي نظام يقبل ملف Docker Compose يستطيع تشغيل KeptBox. أنشئ مكدسًا جديدًا ثم الصق هذا:

<<< ../../../deploy/compose.yml

سيكون المجلد `./data` بجانب ملف المكدس. وإذا أردت ملفاتك في مكان آخر، فاكتب مسارًا كاملًا مكانه.

التالي: [الخطوات الأولى](/start/first-steps).
