# Open Desktop

**English** · [简体中文](README.zh-CN.md)

![Open Desktop on a computer and a phone](docs/banner.svg)

<p align="center">
  <a href="Update/version.txt"><img src="https://img.shields.io/badge/version-v0.1.1-2858D9" alt="Client version: v0.1.1"></a>
  <a href="https://github.com/shi-YangYang/open-desktop/actions/workflows/release.yml"><img src="https://github.com/shi-YangYang/open-desktop/actions/workflows/release.yml/badge.svg?branch=main" alt="Release workflow on main"></a>
  <a href=".github/workflows/build.yml"><img src="https://img.shields.io/badge/desktop-Windows%20%C2%B7%20macOS%20%C2%B7%20Ubuntu-2858D9" alt="Desktop: Windows, macOS and Ubuntu"></a>
  <a href="Mobile/"><img src="https://img.shields.io/badge/mobile-Android%20%C2%B7%20iOS-00897B" alt="Mobile clients: Android and iOS"></a>
</p>

Open Desktop lets you control a computer from your phone, tablet or another computer. You can transfer files and sync clipboard text. Screen and input data are encrypted end to end and travel through a relay you can host yourself.

## Quick start

Windows x64, Apple silicon Macs and Ubuntu x64 can both share and control desktops. Android ARM64, iPhone and iPad are controllers only. For iPhone and iPad, [build the iOS client from source](Tools/launch/ios.mjs).

1. **Install the clients.** Open the same relay’s HTTPS address on both devices to reach its download page (`/download`).
2. **On the computer you want to control**, select **Start sharing** (开启共享). Leave the password blank to generate one on first use.
3. **On the other device**, scan the QR code with your phone or enter the 9-digit device code and connection password. Select **Connect** (连接) to see the remote desktop.

If your relay uses DingTalk, sign in to the configured organization on both devices first. If the computer asks for an activation code, request one from your relay administrator.

## Run from source

Use Node.js 20+ with npm and Go 1.26.2+. Desktop builds also require stable Rust and a native C toolchain. For mobile builds, check the [Node.js requirements](Mobile/package.json).

```sh
git clone https://github.com/shi-YangYang/open-desktop.git
cd open-desktop
npm run dev
```

Choose a target in the terminal. Select `web` to start the local relay and [admin console](http://127.0.0.1:48700/myadmin). Sign in with the contents of the `admin.key` file shown in the terminal.

For a production client, copy [`.env.example`](.env.example) to `.env`, set `SPARK_SHARKODE_PUBLIC_URL` to your relay’s HTTPS address and run `npm run prod`.

## License

UNLICENSED
