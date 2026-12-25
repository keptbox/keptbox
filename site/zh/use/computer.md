---
description: "让你的 Windows、macOS 或 Linux 电脑上的文件夹与 KeptBox 服务器上的保持一致：安装桌面程序，选择文件夹，按需下载文件。"
---

# 在你的电脑上

桌面程序让电脑上的文件夹与服务器上的文件夹双向保持同步。它适用于装有 Intel 或 AMD 处理器的 Windows 和 Linux 电脑，也适用于 Mac。你也可以使用网页应用，或者把文件当作[网络驱动器](/use/webdav)。

<Shot name="computer" alt="桌面程序正在同步文件" />

## 在 Windows 上安装 {#install-it-on-windows}

适用于 Windows 10 及更新版本。

1. 下载 [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) 并打开它。
2. Windows 还不认识这个安装程序，会提示“Windows 已保护你的电脑”。点击 **更多信息**，然后点击 **仍要运行**。
3. KeptBox 会安装到你的账户下并自动打开，不需要管理员权限。

## 在 Mac 上安装 {#install-it-on-a-mac}

适用于 macOS 13 及更新版本，支持 Apple 和 Intel 处理器的 Mac。

1. 下载 [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg)，打开后把 **KeptBox** 拖到 **Applications** 文件夹。
2. 从 Applications 打开 KeptBox。macOS 还不认识它，会提示无法打开。点击 **完成**，不要点 *移到废纸篓*。
3. 打开 **系统设置 → 隐私与安全性**，向下滚动到 *“KeptBox”已被阻止*，然后点击 **仍要打开**。这只需要做一次。

## 在 Linux 上安装 {#install-it}

| 你的系统 | 文件 | 方法 |
|---|---|---|
| 任何 Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | 设为可执行文件并打开 |
| Debian 12、Ubuntu 22.04、Mint 21 及更高版本 | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora、RHEL 9 及更高版本 | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch、Manjaro、EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

<strong>AppImage</strong> 是一个无需安装即可运行的单文件程序。把它放在一个可以长期存放的位置，比如主目录下的 <em>Applications</em> 文件夹。右键点击它，打开属性，允许它作为程序运行（或执行 `chmod +x KeptBox-x86_64.AppImage`），然后双击运行。它会把自己添加到菜单中。如果提示缺少 FUSE，请安装 `fuse3`，或用 `--appimage-extract-and-run` 启动它。

## 启动 {#start}

1. 打开 KeptBox，用服务器地址和你的账户登录。
2. 选择要同步的内容：所有文件，或部分文件夹。
3. 关闭窗口。KeptBox 会继续在时钟旁边（在 Mac 上是菜单栏）的托盘中运行。从现在起，它会随电脑一起启动；你可以在设置中关闭这一点。

**服务器上有多块磁盘？** 可以在 **服务器上的磁盘** 下选择文件夹要放到哪里。磁盘未连接时，它的文件夹会等待，两边都不会删除任何内容。

你在电脑上做的更改大约两秒后就会出现在服务器上，反过来也一样。在 <strong>Folders</strong> 下可以不包含子文件夹：它们会留在服务器上，不占用这里的空间。

<strong>Files on demand</strong>（Linux）会显示所有文件，并在你打开某个文件时下载它。它需要 `fuse3`。你可以在添加文件夹时开启，也可以稍后在 <strong>文件夹</strong> 下开启。

## 桌面、文档和图片 {#own-folders}

首页和 **文件夹** 下的 **备份此电脑** 会立即把这三个文件夹保存在服务器上，它们本身仍留在原处。在服务器上，它们位于以这台电脑命名的文件夹里。由 OneDrive 同步的文件夹会被排除，Mac 上的“照片”“音乐”和“电视”资料库也一样。

## 使用电池时 {#on-battery}

**设置 → 使用电池时暂停**：重新接通电源之前，不会上传或下载任何内容。点 **继续** 会立即恢复。

## 在文件管理器中 {#in-your-file-manager}

**在 Windows 和 Mac 上**，设置里有两个开关：

- **文件上的状态图标**：绿色对勾表示文件在服务器上，蓝色箭头表示正在上传，红色表示无法保留。在 Mac 上，macOS 会在“系统设置”中询问一次；右键菜单里也有 KeptBox 菜单。在 Windows 上，需要管理员同意一次。如果图标没有显示，请退出登录后再重新登录。
- **像磁盘一样显示**：让 KeptBox 文件夹显示在文件资源管理器左侧和“此电脑”中，或者显示在访达的边栏中。

<strong>在 Dolphin 中</strong>（KDE 的文件管理器），每个文件都会显示它是否在服务器上，右键菜单里还有 KeptBox 菜单。在 <strong>Settings → Show in Dolphin</strong> 下开启它。它需要 KDE Plasma 6。

## 在共享菜单中 {#in-the-share-menu}

不在任何 KeptBox 文件夹里的文件，也可以直接从原地上传。选中它们，打开“共享”菜单并选择 KeptBox。会弹出一个小窗口，显示这些文件，并问你要传到服务器上的哪个文件夹；它会记住上次选的文件夹。服务器上的内容不会被覆盖：如果已有同名文件，新文件会自动加上编号。

- **Linux、KDE**：右键点击，选择 **共享 → 上传到 KeptBox**。请先开启 **设置 → Show in Dolphin**，然后注销并重新登录一次。在 Thunar 中位于 **Send To** 下，在 Nemo 中直接位于右键菜单里，在 GNOME 的 **文件** 中位于 **Scripts** 下。
- **Mac**：右键点击，选择 **共享 → KeptBox**。请先开启 **设置 → 在共享菜单中显示 KeptBox**。
- **Windows**：右键点击，选择 **发送到 → KeptBox**。在 Windows 11 上位于 **显示更多选项** 下。

## 新版本 {#new-versions}

KeptBox 每天会在 GitHub 上查找一次新版本，并在窗口中显示出来。你可以在设置中关闭此功能，也可以在那里点击 **立即查看**。不会有任何东西自动安装：

- 点击 <strong>Install</strong> 后，AppImage 会在其签名验证通过后替换为新版本。然后点击 <strong>Start again</strong>。AppImageUpdate 及类似程序也可以更新它，并且只下载发生更改的部分。
- 在 Windows、Mac 上以及对于软件包，<strong>下载</strong> 会打开该版本的页面。像第一次那样安装新版本即可。

## 移除 {#remove-it}

在 Windows 上：**设置 → 应用 → 已安装的应用 → KeptBox → 卸载**。

在 Mac 上：在设置中关闭 **随电脑启动** 和 **像磁盘一样显示**，从菜单栏退出 KeptBox，然后把 Applications 里的 KeptBox 移到废纸篓。

在 Linux 上：`sudo apt remove keptbox-desktop`、`sudo dnf remove keptbox-desktop`、`sudo zypper remove keptbox-desktop` 或 `sudo pacman -R keptbox-desktop`。删除 AppImage。你同步的文件夹会保持原样，无论是在电脑上还是服务器上。设置位于 `~/.config/KeptBox`，Windows 上位于 `%AppData%\KeptBox`，Mac 上位于 `~/Library/Application Support/KeptBox`。
