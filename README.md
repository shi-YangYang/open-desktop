<img src="Shared/Web/open-desktop.svg" width="72" alt="">

# Open Desktop

[![版本 v0.1.0](https://img.shields.io/badge/version-v0.1.0-2858D9)](Update/version.txt)
[![CI](https://github.com/shi-YangYang/open-desktop/actions/workflows/ci.yml/badge.svg)](https://github.com/shi-YangYang/open-desktop/actions/workflows/ci.yml)
[![桌面端：Windows、macOS、Ubuntu](https://img.shields.io/badge/desktop-Windows%20%C2%B7%20macOS%20%C2%B7%20Ubuntu-2858D9)](Desktop/)
[![移动端：Android、iOS](https://img.shields.io/badge/mobile-Android%20%C2%B7%20iOS-00897B)](Mobile/)

Open Desktop 是一款支持自建中转服务的远程桌面应用。用手机、平板或另一台电脑操作远程桌面、传输文件、同步剪贴板。所有远程会话均通过中转服务传输，画面和操作保持端到端加密。

Windows x64、Apple 芯片 Mac 和 Ubuntu x64 既能共享桌面，也能控制其他电脑。Android ARM64、iPhone 和 iPad 可用来控制电脑。

## 快速开始

1. 在两台设备上打开同一个中转站的 HTTPS 地址，下载并安装客户端。
2. 在被控电脑上点击「开启共享」。连接密码留空会生成 8 位随机数字，也可以自定 4～8 位数字。
3. 在手机、平板或另一台电脑上输入 **9 位设备代码和连接密码**，也可以扫码或粘贴配对链接。

设备代码和连接密码每 24 小时一起刷新。停止共享后不能连接，在有效期内重新开启可沿用原代码和密码。等待配对时可随时更换密码。二维码和配对链接仅限当次邀请使用。

被控电脑开启「24小时免验证」后，已配对的设备可以直接重连。每次连接成功或每 5 分钟收到有效心跳，都会重新计时。在「设备列表」中点「断开连接」，下次连接需要重新验证。

已启用钉钉的中转站，登录指定企业后即可共享。未启用时，新电脑首次共享需要管理员在「设备权限」生成一次性激活码；未配置管理后台的独立中转站由管理员在本机完成首次接入。

## 从源码运行

需要 Node.js 20+、npm 和 Go 1.26.2+。构建桌面端还需要 Rust stable 和本机 C 编译器。

```sh
git clone git@github.com:shi-YangYang/open-desktop.git
cd open-desktop
npm run dev
```

按提示选择平台。只想体验管理后台，可直接运行 `npm run dev:web`，打开[本地后台](http://127.0.0.1:48700/myadmin)，用终端提示的 `admin.key` 文件内容登录。

构建正式客户端时，复制 [`.env.example`](.env.example) 为 `.env`，填写中转站的 HTTPS 地址，再运行 `npm run prod` 选择平台。

## 发布与部署

- [Release](.github/workflows/release.yml)：生成客户端安装包和签名清单，保存为 GitHub Release 草稿。在管理后台 `/myadmin` 上架后，用户即可从 `/download` 下载。
- [Deploy relay](.github/workflows/deploy-relay.yml)：在 GitHub Actions 中选择 `main`，更新[已有中转站](Tools/deploy/)、下载页和管理后台。更新会中断当前远控。

<details>
<summary>首次配置 GitHub Actions</summary>

在仓库变量中设置 `SPARK_SHARKODE_PUBLIC_URL`，并在 **Settings → Environments** 创建两个仅允许 `main` 部署的环境：

- `release`：添加密钥 `SPARK_SHARKODE_PUBLISHER_KEY`、`ANDROID_KEYSTORE_BASE64`、`ANDROID_KEYSTORE_PASSWORD`、`ANDROID_KEY_ALIAS`。密钥密码与密钥库密码不同时，另设 `ANDROID_KEY_PASSWORD`。
- `relay-production`：设置变量 `RELAY_SSH_USER`、`RELAY_SSH_PORT`（默认 `22`），添加部署私钥 `RELAY_SSH_KEY` 和已核对的 `RELAY_KNOWN_HOSTS`。中转地址须为 `https://公网IPv4`，与服务器 `relay.env` 一致。

</details>
