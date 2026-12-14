---
aside: false
---

# Paramètres

Les préférences de chaque personne se trouvent dans l'application web. Voici les paramètres propres au serveur.

<!--@include: ../_install.md#settings-->

## Où les placer {#where-to-put-them}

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

Redémarrez ensuite le serveur :

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
