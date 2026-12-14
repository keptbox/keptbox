---
aside: false
---

# Ayarlar

Her kişinin kendi tercihleri web uygulamasındadır. Bunlar sunucunun kendi ayarlarıdır.

<!--@include: ../_install.md#settings-->

## Nereye yazılır {#where-to-put-them}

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

Ardından sunucuyu yeniden başlatın:

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
