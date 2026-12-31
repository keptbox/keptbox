<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox 徽标">

# KeptBox

### 你的文件，安放家中。

专属于你的私有云，用于存放文件、照片、音乐和手机备份。<br>
一台小巧的服务器，运行在你自己的电脑上，配有网页、Android、Windows、macOS 和 Linux 应用。<br>
免费且开源。

[![最新版本](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![许可证：AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![服务端：Go](https://img.shields.io/badge/server-Go-00add8)
![应用：Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![赞助](https://img.shields.io/badge/sponsor-♥-db61a2)](#支持-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · **中文** ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*本文为翻译版本，以英文 README 为准。*

**[文档](https://keptbox.github.io/keptbox/zh/)** ·
[快速上手](#一分钟快速上手) ·
[核心功能](#核心功能) ·
[客户端应用](#客户端应用) ·
[安全性](#经得起检验的安全性) ·
[路线图](#后续计划) ·
[支持项目](#支持-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Web 应用中的文件和文件夹">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>空闲内存占用</td>
    <td align="center"><b>1 个程序</b><br>无需配置数据库</td>
    <td align="center"><b>10 种语言</b><br>欢迎补充你的语言</td>
    <td align="center"><b>3,800+ 项测试</b><br>每次变更前自动运行</td>
    <td align="center"><b>0</b><br>广告、追踪与付费套餐</td>
  </tr>
</table>

## 为什么选择 KeptBox

- 📱 **手机自动备份。** 相机、WhatsApp 以及你选择的任意文件夹，在后台自动备份到你自己的硬盘。
- 🖼️ **每张照片都容易找到。** 时间线、照片中的人物、地图、相册、回忆，还能按照片里写下的文字搜索。
- 💻 **电脑上也能用。** 适用于 Windows、macOS 和 Linux 的程序，可以让两边的文件夹保持一致，也可以只做备份。
- 🗂️ **文件始终保持原样。** 硬盘上的普通文件夹，任何程序都能直接访问。即使停用 KeptBox，你的所有文件依然完好无损。
- 🪶 **老旧电脑也能轻松运行。** 空闲时内存占用约 60 MB，一台 Raspberry Pi 4 或 1 GB 内存的服务器就绰绰有余。
- ⏪ **误删了？随时找回。** 提供回收站、历史版本，以及 Rewind 功能，可将整个文件夹恢复到过去某一天的状态。
- 🔒 **真正的隐私保护。** 支持通行密钥（Passkey）、两步验证，以及连你自己的服务器都无法读取的加密保险库。
- 👨‍👩‍👧 **专为全家打造。** 每人拥有独立账号和存储配额，支持共享文件夹与相册，分享链接可设置密码和有效期。
- 🚚 **轻松迁移。** 可直接从 Nextcloud、ownCloud、Immich、Dropbox、Google Takeout 或 NAS 迁入全部数据。

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="KeptBox Web 应用的照片页面：按日期排列的家庭照片时间线"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="在地图上查看照片"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="我的文件"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="带有密码和有效期的分享链接"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind：还原文件的昔日状态"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="服务器无法读取的加密保险库"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Android 应用首页：可用空间、最新照片和文件">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="手机上的我的文件">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="应用的备份页面">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Android 应用中的照片">
</p>

<p align="center"><sub>演示用的虚构家庭媒体库。照片来自 Unsplash（详见<a href="#致谢">致谢</a>）。</sub></p>

## 一分钟快速上手

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

打开 `http://<your server>:8080` 并创建你的账号。就这么简单：你的文件存放在 `./data/files/<username>/`。

不使用 Docker，或想在外出时远程访问？**[官方文档](https://keptbox.github.io/keptbox/zh/)** 一步步介绍了各种方式。

## 核心功能

| | |
|---|---|
| **照片和视频** | 按日、月和年的时间线，照片中的人物，地图、相册、往年今日的回忆、动态照片、幻灯片播放、旋转和裁剪。搜索能找到照片里写下的文字。人脸和文字都在你自己的服务器上识别，需要时手动开启（会占用更多内存）。 |
| **清理** | 几乎相同的照片、模糊照片、截图、完全相同的文件，以及最大和最旧的文件。由你决定删除哪些。 |
| **手机备份** | 新照片、视频和任意文件夹，在后台自动备份，只发送一次，中断后可以续传。支持仅限 Wi-Fi、移动数据上限、按相册或日期分文件夹。服务器上的副本比对一致后，就能释放手机空间。 |
| **文件** | 支持任意大小文件的断点续传、按文件名与文档内容搜索以及收藏夹。PDF、Word、Excel、PowerPoint、视频、音乐、Markdown、压缩包和 3D 模型均可直接在浏览器中打开。 |
| **电脑** | 在 Windows、macOS 和 Linux 上让文件夹保持一致，或只做备份，并在文件上显示状态图标。Linux 上还支持按需文件。其他程序可通过 WebDAV 访问。 |
| **音乐** | 按专辑、艺人和文件夹浏览歌曲，带封面、播放队列和睡眠定时器，还能把歌曲离线保存在手机上。 |
| **分享** | 支持设置密码、有效期和上限的链接，供他人上传的链接，以及与服务器上的人共享文件夹和相册。 |
| **隐私** | 加密保险库、锁定文件夹、通行密钥、两步登录，以及为每个程序设置的应用密码。 |
| **撤销** | 回收站、旧版本，以及针对整个文件夹的回溯功能。 |
| **运行与维护** | 每人独立账户和存储配额，多块磁盘（包括已经有文件的磁盘），每晚备份到另一块磁盘或加密后备份到云端，以及签名更新。内置 SQLite，也可按需使用 PostgreSQL。 |

完整清单，每一项都有专门页面介绍：**[全部功能](https://keptbox.github.io/keptbox/start/features)**。

## 客户端应用

最新版本是 **0.10.10**（[更新内容](../releases/0.10.10.md)）。

| | |
|---|---|
| **Web** | 完整功能，任意浏览器均可使用，随服务端内置提供。 |
| **Android** | APK 可在 [Releases](https://github.com/keptbox/keptbox/releases/latest) 页面下载，可通过 Obtainium 保持自动更新。F-Droid 和 Google Play 即将上线。 |
| **Linux** | 在你的电脑上让文件夹保持一致，或仅做备份，并支持按需文件：提供 AppImage、.deb、.rpm 和 Arch 安装包，见 [Releases](https://github.com/keptbox/keptbox/releases/latest) 页面。[安装方法](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | 适用于 Windows 10 及更新版本的同步与备份程序，可在文件上显示状态图标：[KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe)。 |
| **macOS** | 适用于 macOS 13 及更新版本的同步与备份程序，支持 Apple 和 Intel 芯片：[KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg)。 |
| **iPhone、iPad** | 在浏览器里使用 Web 应用。专属应用正在开发中。 |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="在 GitHub 获取" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="在 Obtainium 获取" height="40"></a>
</p>

## 经得起检验的安全性

- **超过 3,800 项自动化测试**覆盖服务端、Web 应用和 Android 应用，每次变更合入前都会运行。
- **测试本身也会被检验。** 我们会故意破坏保护文件、账号和分享的代码，以验证测试能够捕获问题。
- **主动自我攻防。** 登录、分享链接、文件上传和加密保险库都有专门尝试突破防线的测试，[书面安全评审记录](../../docs/reviews/)说明了发现并修复的问题。
- **更新经过签名校验，** 升级前会先复制备份数据库，且绝不触碰来自更高版本的数据库。
- **一切公开透明。** [威胁模型](../../docs/threat-model.md)、[从他人安全事件中汲取的教训](../../docs/security-lessons.md)和[每项决策的缘由](../../docs/adr/)均存放在本仓库中。

与任何存储系统一样，请再保留一份副本：只要指定存放位置，KeptBox 每天夜间都会自动为你备份。发现漏洞？请参阅 [SECURITY.md](../../SECURITY.md)。

## 帮助改进 KeptBox 的语言翻译

KeptBox 支持英语、土耳其语、阿拉伯语、中文、法语、德语、日语、葡萄牙语、俄语和西班牙语。其中八种语言由机器翻译，母语者一眼就能看出哪些表述可以更自然。**你不需要会编程：**
[查看如何修正译文或添加你的语言](https://keptbox.github.io/keptbox/zh/about/translating)。

有功能无法正常工作，或缺少你想要的特性？欢迎[反馈问题](https://github.com/keptbox/keptbox/issues/new?template=problem.yml)或[提出建议](https://github.com/keptbox/keptbox/issues/new?template=idea.yml)。每一条反馈我们都会阅读。

## 后续计划

Windows 上的按需文件 · iOS 应用 · F-Droid 和 Google Play · 外部安全审计 · 以普通文件形式保存的笔记功能。查看先后顺序以及如何参与讨论：[路线图](https://keptbox.github.io/keptbox/about/roadmap)。

## 开发团队

由一名资深软件工程师决定 KeptBox 的定位与使用体验，并每天在真实的家庭服务器和手机上实际使用。每一项变更都要经过完全相同的测试与审查，而且所有内容都在这里公开，可供查阅和运行。

想自行构建？安装 Go 1.27+、Node.js 24+ 和 pnpm 后，运行 `make build` 即可生成 `./bin/kept`。如需修改代码，请参阅 [CONTRIBUTING.md](../../CONTRIBUTING.md)。

## 支持 KeptBox

KeptBox 免费且永久保持免费：没有付费套餐、没有广告、没有投资人。如果它对你有帮助，欢迎支持它继续发展：

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="请我喝杯咖啡" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="加密货币" height="36"></a>
</p>

请仅信任本仓库 [docs/funding.md](../../docs/funding.md) 中列出的赞助方式。

## 开源许可

- 代码：[GNU AGPL v3](../../LICENSE)。你可以自由使用、修改和自托管。如果你分发软件或将其作为网络服务提供，须在同一许可证下公开你的修改。
- KeptBox 名称和徽标为商标，不在代码许可证覆盖范围内：详见 [TRADEMARK.md](../../TRADEMARK.md)。
- 贡献按[贡献者许可协议](../../CLA.md)接受。

## 致谢

截图和宣传视频中的照片均出自 [Unsplash](https://unsplash.com) 摄影师之手，由 [Lorem Picsum](https://picsum.photos) 提供。每张照片的作者均由 [promo/dataset/photos.py](../../promo/dataset/photos.py) 列出并写入 `credits.txt`。视频制作方式见 [promo/README.md](../../promo/README.md)。
感谢各位创作者，也感谢 KeptBox 所依托的开源项目：Go、SQLite、PostgreSQL、Svelte、Flutter，以及 `go.mod`、`package.json` 和 `pubspec.yaml` 中列出的各个开源库。
