# 常见问题

### 它是免费的吗？ {#is-it-free}

是的。KeptBox 是基于 AGPL-3.0 协议的自由软件。大家需要的功能永远不会收费，也不会把免费功能改成付费。如果它对你有帮助，你可以[支持这个项目](https://github.com/keptbox/keptbox#support-keptbox)。

### 有 iPhone 应用或电脑客户端吗？ {#is-there-an-app-for-iphone-for-my-computer}

目前还没有。在 iPhone 上可以在浏览器里使用网页应用；在电脑上可以使用网页应用，或者把文件挂载为[网络驱动器](/use/webdav)。桌面程序和 iOS 应用已经列入[开发路线图](/about/roadmap)。

### 我还能用其他程序操作这个文件夹吗？ {#can-i-keep-using-the-folder-with-other-programs}

可以。你可以随意修改 `files/<username>/` 里的文件，KeptBox 会自动跟进。不过，在外部修改的文件不会保留旧版本，因为 KeptBox 只能在改动发生后才察觉到。

### 它可以运行在哪些设备上？ {#where-can-it-run}

任何搭载 64 位处理器的 Linux 服务器都可以，比如 Ubuntu、Debian、Fedora 或其他发行版，无论是普通电脑、Raspberry Pi 还是租用的服务器都行。只要 NAS 配备 64 位处理器且能运行 Docker，官方镜像通常也能正常运行。

### 没有互联网能用吗？ {#does-it-work-without-the-internet}

可以。在家里，所有功能都能在局域网内正常工作。只有地图图片需要连接互联网。

### 可以多人一起使用吗？ {#can-several-people-use-it}

可以。每个人都有自己的[账户](/run/people)和独立的文件空间，你们也可以互相[共享](/use/sharing)文件夹和相册。

### 磁盘满了会怎么样？ {#what-happens-when-the-disk-is-full}

在磁盘彻底写满之前，系统就会拒绝新的上传，这样数据库仍可正常写入，你也能继续登录并删除文件。

### 是谁开发的？ {#who-makes-it}

由一名资深软件工程师和人工智能 Claude 协作完成。工程师决定 KeptBox 的产品定位和使用体验，每天都在真实的家庭服务器和真机上使用它，亲自测试每一个版本，把不够好的地方打回重做；Claude 负责编写大部分代码。KeptBox 正是这样历经数百轮打磨才诞生的。

每一次改动都必须通过全部测试，每一项决策也都[记录了背后的原因](https://github.com/keptbox/keptbox/tree/main/docs/adr)，你可以自己判断它的品质。
