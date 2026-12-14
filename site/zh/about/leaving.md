# 如何退出使用

你随时都可以停止使用 KeptBox，不会丢失任何东西，也没有什么需要取消的。

## 你的文件本来就在那里 {#your-files-are-already-there}

它们都是以原本的文件名存放在数据目录的 `files/<username>/` 里的普通文件和普通文件夹。停掉 KeptBox，把那个文件夹复制到任何你想放的地方即可。读取它们不需要任何专用程序。

## 无法直接访问服务器时 {#without-access-to-the-server}

*设置 → 文件 → 导出我的所有文件*可以把你的全部文件打包成一个 zip。

## 哪些内容不会一起带走 {#what-does-not-come-along}

- **保险库。** 其中的文件在磁盘上是加密存储的，所以请先将它们取出：在保险库中选中这些文件，然后下载，或者选择**移到我的文件**。
- **相册、人物姓名、共享和链接**保存在数据库中，而不是文件本身。相册里的照片仍会留在各自的文件夹中。
- **历史版本和回收站**存放在数据目录的 `.kept/` 里，使用的是只有 KeptBox 才能识别的名称。如果里面还有需要的内容，请先还原。

## 卸载 KeptBox {#removing-it}

如果使用 Docker，在 `compose.yml` 所在目录运行 `docker compose down`。如果使用 systemd，运行 `sudo systemctl disable --now keptbox`。这两种方式都不会动到数据目录。等你确认已经拿走所有文件后，再自行删除它即可。
