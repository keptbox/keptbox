# 导入文件

在 *设置 → 文件 → 导入文件* 中，KeptBox 可以从文件当前所在的位置把它们拉取过来。所有内容都会放进“我的文件”里的一个新文件夹，原位置不会有任何变动。导入会在后台进行，你可以放心关闭页面。

<Shot name="bring-in" alt="导入文件：选择文件所在位置" />

## 从 Nextcloud、ownCloud 或 NAS 导入 {#from-nextcloud-owncloud-or-a-nas}

按对方设置里显示的样子输入它的 WebDAV 地址，再填上你的用户名和密码。这些信息只用于本次导入，不会被保存。

## 从 Google 导入 {#from-google}

1. 打开 [takeout.google.com](https://takeout.google.com)，选择 Drive 和 Google Photos，格式选 `.zip` 文件。
2. 等 Google 生成压缩包后，把它们下载下来，再上传到“我的文件”。
3. 在 *导入文件* 中选择其中一个压缩包。照片会保留原本的拍摄日期。

## 从 Immich 导入 {#from-immich}

输入你打开 Immich 时使用的地址和一个 API 密钥：在 Immich 中前往 *Account settings → API keys → New API key*。该密钥需要具备读取资源、相册和用户信息以及下载资源的权限；它仅用于本次导入，不会保存。如果 Immich 与 KeptBox 运行在同一台服务器上，请使用其局域网地址（例如 `http://192.168.1.20:2283`），不要使用 `localhost`。

照片和视频会导入到名为 *From Immich* 的文件夹中，按年份各自建立文件夹，并保留拍摄日期。相册会成为同名相册，收藏也会保持为收藏。已归档的项目同样会导入；回收站中的项目和锁定文件夹不会导入。以后再次运行时，只会导入新增的内容：名称和大小相同、已经存在的项目不会重复导入。

一旦 KeptBox 识别出人脸，你在 Immich 中命名过的人员会在 *人员* 中获得相同的名称。在 Immich 中隐藏的人员不会同步。

## 从 Dropbox 导入 {#from-dropbox}

只有当服务器管理员配置了 [Dropbox 应用密钥](/run/settings) 时，才会显示这个选项。在弹窗里打开 Dropbox，授权给 KeptBox，然后粘贴页面上显示的代码即可。

## 从磁盘导入 {#from-a-disk}

如果文件非常多，最快的办法是直接在服务器上把它们复制到数据文件夹里的 `files/<username>/` 中。它们会自动显示出来。如果想让文件留在原来的磁盘上，可以[挂载该磁盘](/run/disks)。
