---
layout: home
title: 自托管文件与照片，安放在你自己的服务器上
titleTemplate: KeptBox
description: "KeptBox 是一款免费、开源、可自托管的文件与照片家园：由你掌控的小型服务器、网页应用、支持照片备份的 Android 应用，以及适用于 Windows、macOS 和 Linux 的程序。如果你只需要管理文件和照片，它是 Nextcloud 的轻量替代之选。"
home:
  badge: 免费开源
  title: 你的文件，
  accent: 就安在家中。
  lead: 所有文件和照片，都存放在你自己的小服务器上。无论在网页、手机还是电脑上，都能随时访问，并与你信任的人共享。
  actions:
    - icon: download
      text: 快速开始
      link: /zh/start/docker
    - icon: smartphone
      text: Android 应用
      link: /zh/download
    - icon: sparkles
      text: 让 AI 陪你一起部署
      link: /zh/start/ai
  webAlt: 网页应用的我的文件页面
  phoneAlt: Android 应用的“主页”页面
  facts:
    - icon: scale
      text: 开源免费，永久如此
    - icon: eye-off
      text: 无广告，无追踪
    - icon: folder
      text: 磁盘上的普通文件
    - icon: cpu
      text: 树莓派也能流畅运行
  featuresTitle: 一切井然有序，且完全属于你
  features:
    - icon: camera
      title: 拍下即备份，照片不丢失
      text: Android 应用会自动备份相机和你选择的文件夹，即使关闭应用也能在后台运行。
      link: /zh/use/phone-backup
    - icon: image
      title: 每张照片，一找就到
      text: 按日期、地图位置、相册、照片中的人物，以及照片里写下的文字轻松浏览。
      link: /zh/use/photos
    - icon: monitor
      title: 电脑上也能用
      text: 适用于 Windows、macOS 和 Linux 的程序，可以让电脑上的文件夹与服务器保持一致，也可以只做备份。
      link: /zh/use/computer
    - icon: undo-2
      title: 误删误改，随时反悔
      text: 内置回收站、历史版本，还有“时光回溯”功能，能把整个文件夹恢复到从前的样子。
      link: /zh/use/undo
    - icon: users
      title: 专为家庭打造
      text: 每人都有独立账户，文件夹和相册可彼此共享，其他亲友也能通过链接查看。
      link: /zh/use/sharing
    - icon: lock
      title: 私密文件，放进保险库
      text: 文件在离开你的设备前就已完成加密，连你自己的服务器也无法读取。
      link: /zh/use/vault
    - icon: disc-3
      title: 音乐也在这里
      text: 按专辑和艺人整理，带封面、播放队列和睡眠定时器。网页、手机和离线都能听。
      link: /zh/use/music
    - icon: package
      title: 轻松迁移
      text: 从 Nextcloud、Immich、Google Takeout、Dropbox 或 NAS 迁入，保留日期和相册。
      link: /zh/use/bring-in
    - icon: hard-drive
      title: 随时离开，毫无束缚
      text: 每个文件都是普通文件夹里的普通文件。就算不再使用 KeptBox，它们也依然完好无损地留在原地。
      link: /zh/about/leaving
  film:
    title: 72 秒看懂 KeptBox
    text: 真实界面演示，虚构家庭故事。
    play: 观看短片
  screensTitle: 先睹为快
  android:
    title: 在手机上，就像日常应用一样顺手
    text: 整个媒体库装进口袋，新拍的照片甚至比你更早回到家。
    points:
      - 在后台自动备份相机、WhatsApp 及其他任意文件夹
      - 将选中的文件保留在手机本地，没网也能随时查看
      - 支持指纹解锁，安全又快捷
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: 下载 Android 版
    how: 查看安装方法
    link: /zh/start/android
    scan: "正在使用电脑？用手机扫一扫即可下载。"
    photosAlt: Android 应用中的照片页面
    backupAlt: 应用的备份页面
  install:
    title: 几分钟即可运行起来
    text: "一个程序，内置网页应用与数据库。使用 Docker，只需这一步："
    copy: 复制
    ways:
      - icon: container
        title: Docker
        text: 在任意 Linux 服务器上最简单的部署方式。
        link: /zh/start/docker
      - icon: terminal
        title: Linux 与树莓派
        text: 单个可执行文件加系统服务，无需 Docker。
        link: /zh/start/linux
      - icon: server
        title: CasaOS 等面板
        text: 直接从家庭服务器的应用商店安装。
        link: /zh/start/home-server
      - icon: sparkles
        title: 让 AI 在旁协助
        text: 它会询问需求、耐心讲解，并一步步引导你完成。
        link: /zh/start/ai
  trust:
    title: 托付珍贵记忆，值得信赖
    text: 由一位资深软件工程师与 AI 团队协作打造。KeptBox 每天都在真实的家庭服务器和手机上运行，它的每一行代码与设计都公开可查。
    numbers:
      - number: "3,800+"
        text: 项自动化测试在每次修改前全部通过
      - number: "2"
        text: 套完整服务端测试，分别运行于 SQLite 与 PostgreSQL
      - number: "110+"
        text: 项架构决策记录，清楚写明前因后果
      - number: "0"
        text: 广告、追踪器，也无需在我们这里注册账户
  feedback:
    title: 发现问题，或有新想法？
    text: 欢迎告诉我们。每一条反馈都会让 KeptBox 变得更好，即使不懂技术也能轻松提交。
    actions:
      - icon: bug
        text: 反馈问题
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: 提出建议
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: 后续规划
        link: /zh/about/roadmap
  support:
    title: 人人免费使用，靠喜爱它的人支持前行
    text: 没有广告，也没有投资人。如果 KeptBox 对你有帮助，欢迎支持它继续成长——哪怕只是点个 Star 或口耳相传。
    actions:
      - icon: heart
        text: 支持 KeptBox
        link: /zh/about/support
      - icon: share-2
        text: 推荐给朋友
        link: /zh/about/support#share-it
gallery:
  - name: my-files
    text: 我的文件
  - name: phone-files
    text: 手机上的“我的文件”
    phone: true
  - name: photos
    text: 每一张照片，按拍摄日期整齐排列
  - name: map
    text: 地图上的照片足迹
  - name: share
    text: 通过链接或与特定人员共享
  - name: phone-map
    text: 手机上的照片地图
    phone: true
  - name: rewind
    text: "时光回溯：让文件回到从前的样子"
  - name: search
    text: 搜索，甚至能搜到文档里的内容
  - name: vault
    text: 连服务器也无法读取的保险库
  - name: administration
    text: 人员、磁盘与备份管理
---
