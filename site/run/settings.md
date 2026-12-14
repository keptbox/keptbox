---
aside: false
---

# Settings

What each person chooses is in the web app. These are the server's own.

<!--@include: ../../docs/install.md#settings-->

## Where to put them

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

Then start it again:

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
