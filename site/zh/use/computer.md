---
description: "让你的 Windows、macOS 或 Linux 电脑上的文件夹与 KeptBox 服务器上的保持一致：安装桌面程序，选择文件夹，按需下载文件。"
---

# 在你的电脑上

桌面程序会让电脑上的文件夹与服务器保持一致，或只做备份。它适用于装有 Intel 或 AMD 处理器的 Windows 和 Linux 电脑，也适用于 Mac。你也可以使用网页应用，或者把文件当作[网络驱动器](/use/webdav)。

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
3. 打开 **系统设置 → 隐私与安全性**，向下滚动到 *“KeptBox”已被阻止*，然后点击 **仍要打开**。每次你下载新版本时，macOS 可能都会再次询问。

## 在 Linux 上安装 {#install-it}

| 你的系统 | 文件 | 方法 |
|---|---|---|
| 任何 Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | 设为可执行文件并打开 |
| Debian 12、Ubuntu 22.04、Mint 21 及更高版本 | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora、RHEL 9 及更高版本 | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch、Manjaro、EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

<strong>AppImage</strong> 是一个无需安装即可运行的单文件程序。把它放在一个可以长期存放的位置，比如主目录下的 <em>Applications</em> 文件夹。右键点击它，打开属性，允许它作为程序运行（或执行 `chmod +x KeptBox-x86_64.AppImage`），然后双击运行。它会把自己添加到菜单中。如果提示缺少 FUSE，请安装 `fuse3`，或用 `--appimage-extract-and-run` 启动它。

### 随系统更新获取新版本 {#repository}

只需添加一次 KeptBox 的软件包仓库，电脑程序的新版本就会随系统的其他更新一起到来。该仓库经过签名，因此你的系统会拒绝非我们提供的软件包。
KeptBox 是否已经安装并不影响。

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` 和 `zypper` 会询问一次是否信任 KeptBox 软件包的密钥。

## 启动 {#start}

1. 打开 KeptBox，用服务器地址和你的账户登录。
2. 选择要同步的内容：所有文件，或部分文件夹。
3. 关闭窗口。KeptBox 会继续在时钟旁边（在 Mac 上是菜单栏）的托盘中运行。从现在起，它会随电脑一起启动；你可以在设置中关闭这一点。

**服务器上有多块磁盘？** 可以在 **服务器上的磁盘** 下选择文件夹要放到哪里。磁盘未连接时，它的文件夹会等待，两边都不会删除任何内容。

你在电脑上做的修改大约两秒后会出现在服务器上，反过来也一样。

### 双向同步，还是仅备份 {#backup-only}

添加每个文件夹时可以选择方式，之后也可以在 <strong>Folders</strong> 中修改：

| 发生什么 | Keep both the same | Back up only |
| --- | --- | --- |
| 电脑上新建或修改了文件 | 会传到服务器 | 会传到服务器，旧文件会保留在它的[版本](/use/undo#old-versions)中 |
| 电脑上删除了文件 | 会移到服务器的回收站 | 会留在服务器上 |
| 服务器上新建或修改了文件 | 会传到电脑 | 不会传到电脑 |
| 服务器上删除了文件 | 也会从电脑上移除 | 会留在电脑上，只有在你修改它时才会重新上传 |

切换方式不会删除任何文件。改回 <strong>Keep both the same</strong> 后，只在服务器上的文件也会传到电脑。

第三种方式是 **Back up into the vault**，见[下文](#into-the-vault)。

### 只选部分文件夹或文件 {#only-some}

在 <strong>Folders</strong> 下可以不包含子文件夹：它们会留在服务器上，不占用这里的空间。

在 <strong>Files to sync</strong>（或 <strong>Files to back up</strong>）中，你可以为每个文件夹选择要同步或备份的文件：

- <strong>Only what I choose</strong>：仅照片、视频、音乐或文档，或按文件名后缀指定的文件，例如 `mp3, flac`。
- <strong>All but what I choose</strong>：除这些以外的全部，例如 `iso, zip`。
- <strong>Hidden files</strong>：关闭后，像 `.env` 或 `.git` 这样的文件会留在原处。

这不会删除任何文件。不再同步的文件会同时留在电脑和服务器上，对它的更改不再从一端同步到另一端。

<strong>Files on demand</strong>（Linux）会显示所有文件，并在你打开某个文件时下载它。它需要 `fuse3`。你可以在添加文件夹时开启，也可以稍后在 <strong>文件夹</strong> 下开启。

### 存入保险库 {#into-the-vault}

你可以把文件夹备份到[保险库](/use/vault)中，在那里连服务器也无法读取它。添加文件夹时选择 **Back up into the vault**，并输入一次保险库的密码。之后它就会自动备份，即使保险库处于锁定状态也一样。

- 每个文件在发送前都会在这台电脑上加密。电脑既不保存密码，也不保存能打开保险库的密钥，因此无法读取其中的内容。
- **你电脑上的文件会保持原样**，任何使用这台电脑的人都能读取。如果电脑可能丢失或被盗，也请加密电脑的磁盘。
- 你在电脑上删除或重命名的文件仍会留在保险库中。文件发生变化时，保险库会保留较新的版本。
- 你在保险库中删除的内容不会自己回来。如果一个文件夹里的所有文件都在那里被删除了，那么它们会全部重新发送。
- 电脑丢了？在浏览器或应用中打开保险库，然后在 **设备** 列表中把它移除。

已经同步或备份过的文件夹不会因此被移入保险库。请先停止同步，再用 **Back up into the vault** 重新添加，然后从服务器和它的回收站中删除那份未加密的副本。

## 桌面、文档和图片 {#own-folders}

首页和 **文件夹** 下的 **备份此电脑** 会立即把这三个文件夹保存在服务器上，它们本身仍留在原处。在服务器上，它们位于以这台电脑命名的文件夹里。它们只会备份，所以你在电脑上删除的内容会留在服务器上；如果你想保持两边一致，请选择 <strong>Keep both the same</strong>。你是否也在这台电脑上保存了 **我的文件** 中的全部内容？那么电脑上会排除那个文件夹，这样就不会有内容在电脑上出现两次。由 OneDrive 同步的文件夹会被排除，Mac 上的“照片”“音乐”和“电视”资料库也一样。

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
- 如果你添加了[仓库](#repository)，Linux 软件包会随你的系统更新一起到来。
- 在 Windows、Mac 上以及对于没有仓库的软件包，<strong>下载</strong> 会打开该版本的页面。像第一次那样安装新版本即可。

## 移除 {#remove-it}

在 Windows 上：**设置 → 应用 → 已安装的应用 → KeptBox → 卸载**。

在 Mac 上：在设置中关闭 **随电脑启动** 和 **像磁盘一样显示**，从菜单栏退出 KeptBox，然后把 Applications 里的 KeptBox 移到废纸篓。

在 Linux 上：`sudo apt remove keptbox-desktop`、`sudo dnf remove keptbox-desktop`、`sudo zypper remove keptbox-desktop` 或 `sudo pacman -R keptbox-desktop`。删除 AppImage。你同步的文件夹会保持原样，无论是在电脑上还是服务器上。设置位于 `~/.config/KeptBox`，Windows 上位于 `%AppData%\KeptBox`，Mac 上位于 `~/Library/Application Support/KeptBox`。
