---
aside: false
---

# 设置

每位用户的个人选项都在网页应用里设置。下面列出的是服务器本身的设置。

<!--@include: ../_install.md#settings-->

## 在哪里配置 {#where-to-put-them}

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

然后重新启动服务器：

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl restart keptbox
```

:::
