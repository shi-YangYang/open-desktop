# Open Desktop

[English](README.md) · **简体中文**

![电脑与手机上的 Open Desktop](docs/banner.svg)

<p align="center">
  <a href="Update/version.txt"><img src="https://img.shields.io/badge/version-v0.1.1-2858D9" alt="客户端版本：v0.1.1"></a>
  <a href="https://github.com/shi-YangYang/open-desktop/actions/workflows/release.yml"><img src="https://github.com/shi-YangYang/open-desktop/actions/workflows/release.yml/badge.svg?branch=main" alt="main 分支的 Release 构建状态"></a>
  <a href=".github/workflows/build.yml"><img src="https://img.shields.io/badge/desktop-Windows%20%C2%B7%20macOS%20%C2%B7%20Ubuntu-2858D9" alt="桌面端：Windows、macOS、Ubuntu"></a>
  <a href="Mobile/"><img src="https://img.shields.io/badge/mobile-Android%20%C2%B7%20iOS-00897B" alt="移动端：Android、iOS"></a>
</p>

用 Open Desktop，你可以从手机、平板或另一台电脑远程操作电脑、传输文件、同步剪贴板文本。画面和键鼠操作经过端到端加密，通过可自建的中转站传输。

## 快速开始

Windows x64、Apple 芯片 Mac 和 Ubuntu x64 既能共享桌面，也能控制电脑。Android ARM64、iPhone 和 iPad 仅作主控端，其中 iPhone 和 iPad 需[从源码构建](Tools/launch/ios.mjs)。

1. **安装客户端**：在两台设备上打开同一中转站的 HTTPS 地址，进入下载页（`/download`）。
2. **在被控电脑上**点击「开启共享」。首次使用时，连接密码留空即可自动生成。
3. **在另一台设备上**输入 9 位设备代码和连接密码，点击「连接」即可看到远程桌面。手机也可以直接扫码连接。

如果中转站启用了钉钉登录，请先在两端登录指定企业。如果电脑提示需要激活码，请向中转站管理员索取。

## 从源码运行

需要 Node.js 20+、npm 和 Go 1.26.2+。桌面端还需要 Rust 稳定版和本机 C 编译工具链。构建移动端前请查看 [Node.js 版本要求](Mobile/package.json)。

```sh
git clone https://github.com/shi-YangYang/open-desktop.git
cd open-desktop
npm run dev
```

在终端选择启动目标。选择 `web` 可启动本地中转服务和[管理后台](http://127.0.0.1:48700/myadmin)，使用终端提示的 `admin.key` 文件内容登录。

构建正式客户端时，将 [`.env.example`](.env.example) 复制为 `.env`，把 `SPARK_SHARKODE_PUBLIC_URL` 设为中转站的 HTTPS 地址，再运行 `npm run prod`。

## 许可证

UNLICENSED
