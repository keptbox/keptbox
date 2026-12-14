<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox 徽标">

# KeptBox

### 你的文件，留在家里。

一个快速、私密、可自托管的文件与照片家园：<br>
包含 Web 应用与 Android 应用，以及一台完全属于你的轻量服务端。

[![最新版本](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![许可证：AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![服务端：Go](https://img.shields.io/badge/server-Go-00add8)
![应用：Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![赞助](https://img.shields.io/badge/sponsor-♥-db61a2)](#支持-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
[Português](README.pt.md) · **中文** ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*本文档为翻译版本，请以英文 README 为准。*

**[文档](https://keptbox.github.io/keptbox/zh/)** ·
[快速上手](#一分钟快速上手) ·
[核心功能](#核心功能) ·
[客户端](#客户端应用) ·
[安全性](#可验证的安全性) ·
[路线图](#未来规划) ·
[支持项目](#支持-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Web 应用中的文件与文件夹">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="在浏览器中打开的 Word 文档"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="按名称和文档内容进行搜索"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="带有密码和有效期的分享链接"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="连服务器也无法读取的保险库"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="时光回溯：让文件回到从前的样子"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="KeptBox Web 应用的照片页面：按日期排列的家庭照片时间线"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="在地图上查看照片"></td>
    <td><img src="../../docs/assets/music.jpg" alt="在浏览器中播放音乐"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="人员、磁盘与备份管理"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Android 应用首页：剩余空间、最新照片和文件">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="手机上的“我的文件”">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="应用的备份页面">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Android 应用的照片页面">
</p>

<p align="center"><sub>演示使用的是虚构的家庭媒体库。照片来自 Unsplash（详见<a href="#致谢">致谢</a>）。</sub></p>

---

KeptBox 把你的文件和照片保存在你自己家里：文件存在你自己的硬盘上，手机照片自动备份，与家人轻松分享，中间没有任何第三方介入。无广告、无遥测，也无需在我们这里注册账号。

它专为电视柜下的小主机而生：**只需一个程序，无需数据库服务、无需 Redis、无需 cron**。一台 Raspberry Pi 4 或 1 GB 内存的 VPS 就足够运行。

## 为什么选择 KeptBox

| | |
|---|---|
| 🗂️ **你的文件依然是普通文件** | 每个文件都以普通文件的形式存放在你的硬盘上。即使停止使用 KeptBox，你的文件夹依然完好无损。通过文件管理器、rsync 或 SMB 复制进去的文件，几秒内就会自动出现。 |
| ⚡ **小巧的单体程序** | 单个 Go 二进制文件，内置 Web 应用。无需安装、更新或维护任何其他组件。 |
| 🛡️ **不损数据的安全升级** | 每个新版本在修改数据库前都会先做备份，支持从任意旧版本平滑升级，并拒绝操作来自更新版本的数据库。升级流程均经过真实旧版本遗留数据目录的测试验证。 |
| 🗑️ **绝不静默删除** | 所有删除内容都会进入回收站，历史版本会被保留，且任意文件夹都可以恢复到过去某一天的状态。未挂载的硬盘绝不会被误判为“文件已全部删除”。 |
| 🔄 **扎实可靠的同步** | 服务端维护稳定的文件 ID、修订版本号和变更日志。重命名操作会被准确追踪，冲突时保留双方版本，中断的上传可断点续传。 |
| 🔒 **原生隐私保护** | 支持通行密钥、两步验证登录、服务端也无法读取的加密保险库，以及带密码和有效期的分享链接。 |

## 核心功能

**文件**：文件夹管理、不限大小的断点续传、回收站、历史版本、按日期回溯、收藏夹、按名称与文档内容搜索，以及直接在浏览器中预览图片、视频、音频、PDF、文本、压缩包和 Word、Excel、PowerPoint 文件。

**照片**：按日期排列的时间线、照片地图、与他人共享相册，以及完全在你自己服务器上完成的人物识别与分组。

**手机备份**：后台自动备份相机及你选择的任意文件夹（包括 WhatsApp），并完整保留手机原有的相册结构。

**分享**：支持设置密码和有效期的分享链接、与其他账号共享文件夹以及共享相册。

**面向家庭管理员**：带存储配额的账号管理、多块硬盘支持（共享或每人独享）、向第二块硬盘进行加密备份、支持 SQLite 或 PostgreSQL（KeptBox 可自行配置并运行）、可供任意文件管理器与 rclone 使用的 WebDAV，以及从 Google Takeout、Dropbox、Immich 和其他 WebDAV 服务器导入数据。

**多语言**：原生支持英语和土耳其语，同时提供阿拉伯语、中文、法语、德语、日语、葡萄牙语、俄语和西班牙语（机器翻译）。[帮助纠正翻译](https://keptbox.github.io/keptbox/zh/about/translating)，或添加你的语言。

## 一分钟快速上手

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

打开 `http://<your server>:8080` 并创建管理员账号。你的文件会保存在 `./data/files/<username>/` 目录下。

如需在家庭网络外通过 HTTPS 访问，可使用 Tailscale（最简单）、Cloudflare Tunnel、Caddy 或 nginx，每种方式均提供经过验证的配置。**[文档](https://keptbox.github.io/keptbox/zh/)** 涵盖了这些方案、所有功能、备份、更新与故障排查。[安装指南](../../docs/install.md) 也以单页形式保留在这里。

## 客户端应用

| | |
|---|---|
| **Web** | 在任意浏览器中使用全部功能，随服务端一同内置。 |
| **Android** | 支持文件、照片、自动备份、离线文件、加密保险库和分享功能。APK 可在 [Releases](https://github.com/keptbox/keptbox/releases/latest) 页面下载，并可通过 Obtainium 保持自动更新。Google Play 与 F-Droid 版本即将上线。 |
| **桌面端** *（即将推出）* | 让电脑与服务器上的文件夹保持双向同步。Linux 预览版正在测试中，可在 Dolphin 中直观显示每个文件是否已留存；Windows 和 macOS 版本随后跟进。详见[未来规划](#未来规划)。 |
| **iOS** | 开发中。 |
| **其他平台** | 通过 WebDAV 连接：支持 Windows Explorer、macOS Finder、Dolphin、Nautilus、rclone。 |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="在 GitHub 获取" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="在 Obtainium 获取" height="40"></a>
</p>

客户端与服务端会在有新版本发布时提醒你，且仅信任使用 KeptBox 密钥签名的发行版。更新只需一条命令；在 KeptBox 可以替换自身程序的情况下，也可在管理后台点击一个按钮完成。

## 可验证的安全性

文件服务器存放着人们最珍视的数据，因此上述所有承诺背后的依据都在本仓库中公开，欢迎随时查阅和运行：

- **超过 2,000 项自动化测试，每次提交前全部运行。** 包括 889 项服务端 Go 测试（整套测试还会在 PostgreSQL 上再跑一遍）、269 项操作真实 Web 应用的浏览器测试，以及 903 项 Android 应用测试。只有当所有测试全部通过后，代码变更才会被合入。
- **经受过检验的测试。** 我们会刻意逐条破坏保护文件、账号和分享机制的代码，以证明对应测试确实会在该失败时报错：目前已累计超过一百项此类变异测试，每一项都记录了所破坏的规则。
- **不仅测试功能，更主动模拟攻击。** 针对登录、分享链接、通过链接上传、加密保险库以及任何读取陌生人文件的路径，我们都编写了尝试攻破它们的测试，并附有书面安全评审：[分享机制](../../docs/reviews/2026-11-sharing-review.md)、[加密保险库](../../docs/reviews/2026-11-vault-review.md)、[首次发布前的全部源代码](../../docs/reviews/2026-12-before-release.md)。
- **每一项决策都有据可查。** 62 份[架构决策记录](../../docs/adr/)详细说明了每次选型的理由与代价。
- **踩过的坑也如实记录。** 详见[安全经验教训](../../docs/security-lessons.md)与[威胁模型](../../docs/threat-model.md)。
- **报告安全漏洞：** 请参阅 [SECURITY.md](../../SECURITY.md)。

0.9 版本是首个公开版本，此前已在真实的家庭服务器上日常使用。外部审计尚未进行，已列入下方清单。请像使用任何存储方案一样保留备份：只要你给它一个位置，KeptBox 每晚都会自动备份。

**有哪里不对，或缺少什么？** [报告问题](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) 或 [提出建议](https://github.com/keptbox/keptbox/issues/new?template=idea.yml)。每一份报告都会被阅读。

## 未来规划

- **桌面客户端**：Linux 客户端结束测试并正式发布，支持按需文件（服务器上的所有文件都在电脑上可见，打开时再下载）；随后推出 Windows 和 macOS 版本
- **iOS 应用**
- **KeptNotes**：笔记以普通 Markdown 文件保存在你自己的文件夹里，搜索、分享、备份和保险库同样适用
- Android 应用上架 **Google Play**
- **外部安全审计**
- 作为可选集成，支持在浏览器中编辑 Office 文档

完整路线图按顺序排列，并说明如何参与建言：[路线图](https://keptbox.github.io/keptbox/zh/about/roadmap)。

## 开发方式

KeptBox 是一名软件工程师与 AI Claude 的团队合作成果。工程师决定 KeptBox 是什么、应该带来怎样的体验，每天在真实的家庭服务器和真实手机上运行它，试用每一个构建，并反馈哪些地方还不够好。大部分代码由 Claude 编写。是数百轮这样的协作，而非一次提示词，把它带到了今天。真正保障安全的是每一次变更都必须经过的关卡，无论由谁编写：上述全套测试、变异测试，以及每项决策的书面依据（[ADR](../../docs/adr/)）。不必轻信我们的一面之词：所有测试、评审和决策记录都在这里，欢迎亲自阅读和运行。

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

从源码构建需要 Go 1.27+、Node.js 24+ 和 pnpm：`make build` 会生成 `./bin/kept`，`tools/check.sh` 会运行全部检查。详见 [CONTRIBUTING.md](../../CONTRIBUTING.md)。

## 支持 KeptBox

KeptBox 免费且开源，未来也始终如此：大家需要的功能绝不会收费，也不会有任何免费功能被移入付费墙。没有广告、没有遥测、没有投资人，项目完全由使用者共同支持。如果它对你有帮助，欢迎助力它继续前行：

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="请我喝杯咖啡" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

加密货币捐赠方式及资金用途详见 [docs/funding.md](../../docs/funding.md)。请仅信任本仓库该文件中列出的地址。

## 许可证

- 代码采用 [GNU AGPL v3](../../LICENSE) 许可。你可以自由使用、修改和自托管。如果你对外分发或将其作为网络服务提供，请在同一许可证下公开你的修改。
- KeptBox 名称与徽标为商标，不在代码许可证覆盖范围内，详见 [TRADEMARK.md](../../TRADEMARK.md)。
- 所有贡献均依据[贡献者许可协议](../../CLA.md)接受。

## 致谢

截图与宣传视频中的照片均出自 [Unsplash](https://unsplash.com) 摄影师之手，并通过 [Lorem Picsum](https://picsum.photos) 提供。[promo/dataset/photos.py](../../promo/dataset/photos.py) 会在其生成的 `credits.txt` 中列出每张照片的作者。视频制作方式详见 [promo/README.md](../../promo/README.md)。
在此致以诚挚感谢，同时感谢 KeptBox 所依赖的开源项目：Go、SQLite、PostgreSQL、Svelte、Flutter，以及 `go.mod`、`package.json` 和 `pubspec.yaml` 中列出的各个库。
