---
aside: false
---

# الإعدادات

الخيارات الخاصة بكل شخص موجودة في تطبيق الويب، أما هذه فإعدادات الخادم نفسه.

<!--@include: ../_install.md#settings-->

## أين تضعها {#where-to-put-them}

::: code-group

```yaml [Docker: compose.yml]
services:
  kept:
    environment:
      KEPT_TRASH_DAYS: "60"
      KEPT_PUBLIC_URL: "https://kept.example.com"
```

```ini [systemd: sudo systemctl edit keptbox]
[Service]
Environment=KEPT_TRASH_DAYS=60
Environment=KEPT_PUBLIC_URL=https://kept.example.com
```

:::

ثم أعد تشغيله:

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
