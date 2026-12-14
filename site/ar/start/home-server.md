---
description: ثبّت KeptBox على CasaOS وZimaOS وPortainer وDockge وأنظمة خوادم منزلية أخرى بملف compose واحد.
---

# على خادم منزلي

CasaOS وZimaOS وأنظمة مشابهة تعطيك صفحة تطبيقات لخادمك. وهي تشغّل تطبيقات Docker، لذا تستطيع تشغيل KeptBox.

## CasaOS وZimaOS {#casaos-and-zimaos}

1. افتح **App Store** ثم **Custom Install**، واضغط زر الاستيراد.
2. الصق هذا الملف في **Docker Compose** ثم أكّد:

<<< ../../../deploy/casaos/docker-compose.yml

3. ثبّته ثم افتح KeptBox من صفحة البدء.

ملفاتك في `/DATA/AppData/keptbox/data/files/<username>/`. وإذا أردت حفظها على قرص آخر، فغيّر ما قبل `:` في وحدة التخزين قبل التثبيت، مثلًا من `/DATA/AppData/keptbox/data` إلى `/mnt/hdd/keptbox`.

::: tip داخل المتجر نفسه
KeptBox ليس بعد في متاجر تطبيقاتهم، وسيُتاح لهم بعد الإصدار الأول.
:::

## Portainer وDockge وغيرهما {#portainer-dockge-and-others}

أي نظام يقبل ملف Docker Compose يستطيع تشغيل KeptBox. أنشئ مكدسًا جديدًا ثم الصق هذا:

<<< ../../../deploy/compose.yml

سيكون المجلد `./data` بجانب ملف المكدس. وإذا أردت ملفاتك في مكان آخر، فاكتب مسارًا كاملًا مكانه.

التالي: [الخطوات الأولى](/start/first-steps).
