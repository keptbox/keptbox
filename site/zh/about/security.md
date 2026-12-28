# 隐私与安全

## 哪些数据会离开你的服务器 {#what-leaves-your-server}

关于你和你的文件的任何信息都不会发送给项目方：没有遥测，无需账户，也没有广告。服务器自身只会向外部请求以下内容：

| 内容 | 请求对象 | 如何关闭 |
|---|---|---|
| 每天检查一次是否有新版本 | GitHub | *管理 → 服务器 → 更新*，或设置 `KEPT_UPDATE_URL=off` |
| 一次性下载用于人脸识别、视频和 PDF 处理的辅助程序（使用 Docker 时不会下载） | GitHub 和 PyPI | `KEPT_HELPERS=off` |
| 一次性下载人脸识别模型 | GitHub | `KEPT_FACES=off` |
| 读取照片中文字的模型（仅开启时下载一次） | Hugging Face | 保持关闭：*管理 → 照片与搜索* |
| 备份到云端或从外部导入文件 | 你选择的服务 | 不配置即可 |

在你允许后，你的浏览器或手机会从 OpenStreetMap 获取[地图](/use/photos#the-map)图片，并从 Esri 获取卫星影像。

## 哪些措施在保护它 {#what-protects-it}

- 密码以 Argon2id 哈希形式存储，并对暴力猜测进行限速。支持[通行密钥和两步登录](/use/signing-in)。
- 如果家里的网络没有启用 HTTPS，手机应用和电脑程序只有在确认连上的是你自己的服务器后，才会发送数据。换个 Wi-Fi 后，
  陌生人的设备可能和你家里的服务器用的是同一个地址。
- 每次升级前都会先备份数据库；磁盘未连接时，绝不会被误判为文件已删除。
- 只有经过项目密钥签名的更新才会被安装。

## 如何检查 {#how-it-is-checked}

- **通过测试检查，每次变更前运行全部测试**：超过 3,800 项，覆盖服务器、Web 应用和 Android 应用。保护文件和账户的代码会被刻意破坏，以确认测试能发现问题。
- **通过攻击它来检查。** 登录、链接、上传和保险库都有尝试攻破它们的测试，以及书面[评审](https://github.com/keptbox/keptbox/tree/main/docs/reviews)。
- **通过日常使用来检查**：每天在真实的家庭服务器和真实手机上使用。
- **通过你来检查。** 所有代码都是公开的，[每项决策背后的理由](https://github.com/keptbox/keptbox/tree/main/docs/adr)也一样。

## 哪些由你决定 {#what-is-up-to-you}

- **普通文件在服务器磁盘上不会加密。** 它们保持为普通文件，因此始终属于你。如果磁盘可能被盗，请加密磁盘，并将最私密的文件放在[保险库](/use/vault)中。

[威胁模型](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md)详细梳理了哪些人可能攻击服务器、有哪些防线能够阻挡他们，以及哪些环节没有防护。

## 如果你在运行服务器 {#if-you-run-a-server}

1. 不要在没有 HTTPS 的情况下将服务器暴露在公网上。[Tailscale](/start/outside#tailscale-simplest-private) 是最简单的安全方案。
2. 为管理员开启两步登录。
3. 在其他地方保留一份[备份](/run/backups)。
4. 有安全修复发布时及时[更新](/run/updates)。KeptBox 会在每个页面的顶部显示相关提醒。

## 发现了漏洞？ {#found-a-flaw}

请不要公开提交 issue。请通过代码仓库 [Security 标签页](https://github.com/keptbox/keptbox/security)上的 **Report a vulnerability** 报告问题。
请参见 [SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md)，了解可以预期什么。
