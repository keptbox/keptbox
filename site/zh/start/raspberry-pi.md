# 在树莓派上

树莓派 4 或更新的型号非常适合运行 KeptBox：体积小、安静，长期开机也很省电。请使用 **64 位**系统：运行 `uname -m` 的结果必须是 `aarch64`。

::: tip 新支持
树莓派版本目前已在模拟器中运行测试过，但还没有在太多真机上验证。如果在你的设备上遇到问题，请[告诉我们](https://github.com/keptbox/keptbox/issues)。
:::

1. **连接一块磁盘**用来存放你的文件。存储卡容量小且容易损耗，外接 USB 硬盘或 SSD 会更好。
   [选择磁盘](/start/disk)介绍了该使用哪种文件系统，以及如何设置开机自动挂载。
2. **安装 KeptBox**：在树莓派上最简单的方式是[使用 Docker 安装](/start/docker)；也可以[不使用 Docker 安装](/start/linux)，下载时选择以 `linux-arm64` 结尾的文件。
3. 如果不使用 Docker，照片中的人脸识别以及视频和 PDF 的缩略图需要额外安装几个系统软件包：

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   然后重启 KeptBox。

首次读取大型照片库时，树莓派会忙碌一段时间。在此期间你仍然可以正常使用。
