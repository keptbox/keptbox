---
aside: false
---

# Einstellungen

Was jede Person selbst wählt, findest du in der Web-App. Hier geht es um die Einstellungen des Servers.

<!--@include: ../_install.md#settings-->

## Wo du sie einträgst {#where-to-put-them}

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

Starte ihn danach neu:

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
