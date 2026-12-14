# On a Raspberry Pi

A Raspberry Pi 4 or newer is a good home for KeptBox: small, quiet, and cheap to leave on. Use a **64-bit** system:
`uname -m` must say `aarch64`.

::: tip New
The build for the Pi has run in an emulator, not yet on many real ones. If something does not work on yours, please
[tell us](https://github.com/keptbox/keptbox/issues).
:::

1. **Attach a disk** and use it for your files. A memory card is small and wears out; a USB disk or SSD is better.
   [Which disk](/start/disk) says which file system to use and how to mount it at boot.
2. **Install KeptBox** [with Docker](/start/docker), which is the simplest on a Pi, or
   [without](/start/linux), with the file that ends in `linux-arm64`.
3. Without Docker, faces in photos and pictures of videos and PDFs need a few of the system's packages:

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Then restart KeptBox.

The first time it reads a large photo library, a Pi is busy for a while. You can use it meanwhile.
