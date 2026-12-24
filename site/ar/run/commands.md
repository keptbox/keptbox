# جميع الأوامر

يتكوّن KeptBox من برنامج واحد هو `kept`. نادرًا ما ستحتاج إلى أكثر من الأمر `serve` الذي يشغّل الخادم، أما بقية الأوامر فلإدارته والعناية به.

::: tip أين تشغّلها
مع **Docker**، شغّلها داخل المجلد الذي يحتوي على `compose.yml`. ومع **systemd**، شغّلها باسم المستخدم `kept` وحدد مجلد البيانات باستخدام `--data-dir`. كل أمر يعرض ما يفعله عند تمرير `-h`، مثل `kept move -h`.
:::

| الأمر | ما يفعله | حالة الخادم |
|---|---|---|
| [`kept serve`](#start-the-server) | يشغّل الخادم | |
| [`kept backup`](#copy-the-database) | ينسخ قاعدة البيانات | يمكن أن يعمل |
| [`kept restore`](#bring-back-an-encrypted-backup) | يستعيد الملفات من نسخة احتياطية مشفّرة | غير مطلوب |
| [`kept move`](#move-the-data-to-another-disk) | ينقل البيانات إلى قرص آخر | متوقف |
| [`kept database copy`](#change-the-database) | ينسخ بين SQLite وPostgreSQL | متوقف |
| [`kept update`](#update-and-go-back) | يثبّت إصدارًا جديدًا، أو يعود إلى السابق | يمكن أن يعمل، أو متوقف للعودة |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | يوقف تسجيل الدخول بخطوتين لأحد الأشخاص | يمكن أن يعمل |
| [`kept version`](#which-version) | يعرض رقم الإصدار الحالي | يمكن أن يعمل |

## تشغيل الخادم {#start-the-server}

تتولى الخدمة أو الحاوية ذلك عنك. وللتشغيل اليدوي عند التجربة:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

جميع خياراته متوفرة أيضًا ضمن [الإعدادات](/run/settings).

## نسخ قاعدة البيانات {#copy-the-database}

هذا الأمر آمن أثناء عمل الخادم، ويعرض لك مكان حفظ النسخة.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

هذا ينسخ قاعدة البيانات وحدها دون ملفاتك؛ راجع [النسخ الاحتياطي](/run/backups).

## استعادة نسخة احتياطية مشفّرة {#bring-back-an-encrypted-backup}

لا تحتاج إلا إلى النسخة الاحتياطية وعبارة مرورها، حتى على جهاز لم يُثبّت عليه KeptBox من قبل. يجب أن يكون المجلد الذي تستعيد إليه فارغًا.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## نقل البيانات إلى قرص آخر {#move-the-data-to-another-disk}

يتحقق الأمر من المساحة المتاحة، ثم ينسخ البيانات ويقارن كل بايت فيها، ولا ينتقل إلى القرص الجديد إلا بعد ذلك. وتبقى النسخة القديمة محفوظة حتى تحذفها بنفسك.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

بعد التأكد من أن كل شيء يعمل كما ينبغي، احذف النسخة القديمة:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

إذا عاد القرص بمسار مختلف، حدّد مكان البيانات الجديد باستخدام `--found /new/path/keptbox` بدلًا من مسار المجلد. تجد المزيد في [اختيار القرص](/start/disk).

## تغيير قاعدة البيانات {#change-the-database}

الطريقة الأسهل هي من *الإدارة ← الخادم ← قاعدة البيانات* في تطبيق الويب. أما يدويًا، فأوقف الخادم أولًا ثم شغّل:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

لا يطرأ أي تغيير على قاعدة البيانات التي تنسخ منها. تجد التفاصيل كاملة، بما فيها طريقة العودة، في صفحة [PostgreSQL](/run/database).

## التحديث والعودة إلى إصدار سابق {#update-and-go-back}

مع Docker، يتم تحديث الصورة نفسها:

```sh
docker compose pull && docker compose up -d
```

من دون Docker:

```sh
sudo kept update --check    # يتحقق فقط مما إذا كان هناك إصدار أحدث
sudo kept update
sudo systemctl restart keptbox
```

للعودة إلى الإصدار السابق، راجع [التحديث والعودة إلى إصدار سابق](/run/updates).

## مساعدة شخص يتعذّر عليه تسجيل الدخول {#help-someone-who-cannot-sign-in}

لشخص فقد هاتفه ورموز الاسترداد الخاصة به:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## معرفة الإصدار {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## عرض السجل {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
