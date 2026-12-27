# 常见问题

### 它是免费的吗？ {#is-it-free}

是的。KeptBox 是基于 AGPL-3.0 协议的自由软件。大家需要的功能永远不会收费，也不会把免费功能改成付费。如果它对你有帮助，你可以[支持这个项目](https://github.com/keptbox/keptbox#support-keptbox)。

### 支持哪些设备？ {#which-devices-does-it-work-on}

服务器运行在 Linux 上。使用时可以用支持任意浏览器的网页应用、Android 应用，以及 [Windows、macOS 和 Linux 程序](/use/computer)。

### iPhone 上能用吗？ {#does-it-work-on-an-iphone}

可以，在浏览器里用：在 Safari 中打开你的服务器地址。你可以在那里看到文件、照片、相册和音乐，也可以分享和上传。新拍的照片还不能自动传到服务器：那需要一个应用，它已列入[开发路线图](/about/roadmap)。在 Android 上现在就可以。

### 它是用来管理照片还是文件？ {#is-it-for-photos-or-for-files}

两者都可以，都在同一个地方。照片有时间线、照片里的人物、地图、相册、回忆、按图片中的文字搜索，还能清理重复的照片。文件则有文件夹、文档内容搜索、旧版本、分享和 WebDAV。[全部功能](/start/features)

### 可以直接使用我现有的照片和文件吗？ {#can-it-use-the-photos-and-files-i-already-have}

可以。[挂载磁盘](/run/disks)，或者把文件夹复制到 `files/<username>/`，里面的内容会原样显示出来。如果内容在别的服务上，KeptBox 还可以[把文件导入进来](/use/bring-in)：从 Immich 导入时会连同相册、收藏和人物姓名一起带过来。

### 把文件放在里面安全吗？ {#is-it-safe-to-keep-my-files-in-it}

你的文件始终是磁盘上的普通文件，而且删除、替换乃至整个文件夹的操作都可以撤销。每次更改前都有超过 3,800 项自动化测试通过，保护文件、账户和链接的代码还会被刻意攻击。[如何检查](/about/security)

和任何存储方式一样，请再保留一份副本。只要给它一个位置，KeptBox 每晚都会[自动备份](/run/backups)。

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

由一名资深软件工程师和人工智能 Claude 协作完成。工程师决定 KeptBox 的产品定位和使用体验，每天都在真实的家庭服务器和真机上使用它，亲自测试每一个版本，把不够好的地方打回重做。KeptBox 正是这样历经数百轮打磨才诞生的。

每一次改动都必须通过全部测试，每一项决策也都[记录了背后的原因](https://github.com/keptbox/keptbox/tree/main/docs/adr)，你可以自己判断它的品质。
