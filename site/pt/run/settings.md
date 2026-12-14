---
aside: false
---

# Configurações

O que cada pessoa escolhe fica no aplicativo web. Estas aqui são as do próprio servidor.

<!--@include: ../_install.md#settings-->

## Onde colocá-las {#where-to-put-them}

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

Depois, inicie o servidor novamente:

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
