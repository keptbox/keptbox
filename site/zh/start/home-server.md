---
description: 在 CasaOS、ZimaOS、umbrelOS、Portainer、Dockge 以及其他家庭服务器系统上安装 KeptBox。
---

# 在家庭服务器系统上

CasaOS、ZimaOS、umbrelOS 这类系统会让你的服务器有一个应用页面。它们能运行 Docker 应用，所以也能运行 KeptBox。

## CasaOS 和 ZimaOS {#casaos-and-zimaos}

1. 打开 **应用商店**，进入 **自定义安装**，再点导入按钮。
2. 把下面的文件粘贴到 **Docker Compose** 里，然后确认：

<<< ../../../deploy/casaos/docker-compose.yml

3. 安装好后，从起始页打开 KeptBox。

你的文件在 `/DATA/AppData/keptbox/data/files/<username>/`。如果想把文件存到另一块磁盘，请在安装前改掉卷配置里 `:` 前面的路径，比如把 `/DATA/AppData/keptbox/data` 改成 `/mnt/hdd/keptbox`。

## umbrelOS {#umbrelos}

1. 打开 **应用商店**，再打开 **⋯** 菜单，进入 **社区应用商店**。
2. 添加这个地址：`https://github.com/keptbox/umbrel-app-store`
3. 打开 KeptBox 商店，安装 KeptBox，然后创建第一个账户。

你的文件在 Umbrel 上该应用的数据文件夹中，位于 `data/keptbox/files/<username>/`。

## Portainer、Dockge 及其他 {#portainer-dockge-and-others}

任何支持 Docker Compose 文件的系统都能运行 KeptBox。新建一个堆栈，把下面的内容粘贴进去：

<<< ../../../deploy/compose.yml

这样，`./data` 文件夹就在堆栈文件旁边。如果想把文件放到别处，就在这里填完整路径。

下一步：[第一步](/start/first-steps)。
