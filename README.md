# spark-sharkode

在自己管理的设备间共享桌面和操作键鼠。Mac 可以共享或控制电脑，Windows 可以共享，Android 和 iOS 可以控制。支持选择显示器或窗口、点击、右键、拖动、滚动、文字输入和常用快捷键。

## 目录

[开发环境](#开发环境) · [启动中转服务](#启动中转服务) · [P2P 直连](#p2p-直连) · [Web 管理后台](#web-管理后台) · [构建客户端](#构建客户端) · [客户端在线更新](#客户端在线更新) · [发布新版本](#发布新版本) · [连接](#连接)

## 开发环境

安装 Node.js 20+、npm 和 Go 1.26.2+，在项目根目录运行：

```sh
npm run dev
```

输入编号或名称选择目标，回车退出。也可以直接运行下面的命令，根目录不需要 `npm install`。

| 目标 | 直接启动 | 行为与条件 |
| --- | --- | --- |
| macOS | `npm run dev:mac` | 在 macOS 14+ 编译、临时签名并运行独立开发版，需要 Apple 命令行工具 |
| Windows | `npm run dev:windows` | 在 Windows 上编译并运行 x64 客户端，其他系统只生成 EXE |
| Android | `npm run dev:android` | 在 macOS/Linux 上构建并启动独立开发版。默认选择唯一在线的 ARM64 模拟器，真机或多设备请指定序列号 |
| iOS | `npm run dev:ios` | 在 Mac 上用完整 Xcode 和 XcodeGen 生成并打开真机工程，选择签名团队和设备后按 ⌘R |
| Web 后台 | `npm run dev:web` | 首次自动安装前端依赖，启动本地中转和 [管理后台](http://127.0.0.1:48700/admin/)。修改前端后刷新页面即可 |
| 仅中转 | `npm run dev:relay` | 本机启动，不启用后台和在线更新；[健康检查](http://127.0.0.1:48700/health) 正常返回 204 |

```sh
npm run dev -- windows --build-only    # 只构建，不启动或安装
npm run dev -- android --device SERIAL # 用 adb devices 查看序列号
npm run dev -- web --port 48701        # 更换本机监听端口
```

开发产物位于 `build/dev/`，iOS 沿用 `build/ios/` 和根目录的 Xcode 工程。Android 工具链见[构建客户端](#构建客户端)，已安装在 SDK 下的 NDK 可自动识别。Linux 可运行后台和中转，没有 Linux 桌面客户端。

Web 和中转仅监听 `127.0.0.1`，每次启动生成临时密钥。登录后台时复制终端所示 `admin.key` 文件的内容。按 Ctrl+C 停止并清理临时密钥。本地更新数据放在 `build/dev/web/releases/`，不使用生产发布目录。客户端联调仍需受信任的 HTTPS 地址。

## 启动中转服务

在服务器安装 Go 1.26.2 或更高版本。生成一次随机密钥，安全保存到密码管理器，在服务器和被控电脑上使用同一个值。不要把它放进源码或配对消息。

```sh
openssl rand -hex 32
```

在项目根目录构建。要启用管理后台和在线更新，请再生成一个**独立的管理密钥**，至少 32 位。下面用 Bash 读取密钥，不写入命令历史。

```bash
go build -trimpath -o build/spark-sharkode-relay ./Cloud
read -rsp '中转密钥: ' SPARK_SHARKODE_KEY; echo
read -rsp '管理密钥（留空则关闭后台和更新）: ' SPARK_SHARKODE_ADMIN_KEY; echo
export SPARK_SHARKODE_KEY SPARK_SHARKODE_ADMIN_KEY
export SPARK_SHARKODE_RELEASE_DIR="$PWD/data/releases"
./build/spark-sharkode-relay
```

默认监听 `127.0.0.1:48700`。将整个 HTTPS 域名反向代理到该地址，保留原始 `Host`（含非默认端口）、`Origin` 和 `Authorization`，允许 `/v1/preview/` 的 WebSocket 升级和长连接。`GET /health` 正常返回 204。客户端只接受系统信任的 HTTPS 证书。

不使用反向代理时，在启动前设置以下变量，客户端地址相应填写 `https://你的域名:8443`：

```bash
export SPARK_SHARKODE_ADDR=:8443
export SPARK_SHARKODE_CERT=/path/to/fullchain.pem
export SPARK_SHARKODE_TLS_KEY=/path/to/privkey.pem
```

## P2P 直连

两端都主动连接中转服务，**被控电脑不需要做端口映射，也不需要另装内网穿透工具**。先通过加密中转显示画面，再尝试 WebRTC 直连。直连成功后，信令连接仍会保留；直连失败或中断，画面和操作可以走中转。重启中转服务需重新配对。

- 取消「仅使用中转」，在控制端看画面上方的「直连」或「中转」，这才是本次连接的实际路径。
- 跨网络使用时，建议在**中转服务器**启动项目自带的 STUN 服务，放行与 HTTPS 对外端口同号的 **UDP**。例如客户端填 `https://desk.example.org:8443`，HTTPS 用 TCP 8443，STUN 用 UDP 8443：

```sh
SPARK_SHARKODE_STUN_ADDR=:8443 go run ./Cloud/cmd/stun
```

使用标准 HTTPS 端口时，UDP 端口相应为 443。普通 HTTP 反向代理不会转发 UDP；若使用 CDN、端口转发或 HTTP/3，请确认该域名和 UDP 端口实际到达 STUN 服务。STUN 帮助发现网络地址，不能保证任意两张网络都能直连。

## Web 管理后台

浏览器打开 `https://你的域名/admin/`，用管理密钥登录，有效期 30 分钟。后台与中转服务共用一个程序，无需单独部署前端。

- **总览**：查看运行时间、连接数、双向实时速率及本次启动以来的中转流量。直连数据不计入中转流量。
- **远程会话**：按状态筛选会话，查看到期时间和中转流量。确认「结束」后撤销本次授权，再次连接需要重新配对。
- **客户端更新**：按平台发布、下架版本。安装包和版本索引保存在 `SPARK_SHARKODE_RELEASE_DIR`（默认 `data/releases`），请使用持久目录，只由一个服务实例写入。更新清单和安装包可匿名下载，不要上传私密文件。

单个安装包最大 256 MiB。使用反向代理时，为 `/v1/admin/releases` 放宽上传限制（如 Nginx 的 `client_max_body_size 260m;`），为上传和下载预留足够的超时时间，服务端最长允许 13 分钟。

**修改界面**：管理台由 React、TypeScript 和 [beUI](https://beui.dev/) 组件构建。发布前端改动时，在项目根目录执行：

```bash
npm --prefix Cloud/admin ci && npm --prefix Cloud/admin run build
go build -trimpath -o build/spark-sharkode-relay ./Cloud
```

日常开发使用 `npm run dev:web`，不改写 `Cloud/admin/dist/`。正式发布时保留最新的 `dist/`，重新构建并启动中转服务后生效。

## 构建客户端

在项目根目录执行，输出位于 `build/`。

| 平台 | 命令 | 要求 |
| --- | --- | --- |
| macOS 14+ | `bash Tools/build-mac.sh` | Apple 命令行工具，默认本机临时签名 |
| Windows x64 | `GOOS=windows GOARCH=amd64 go build -trimpath -o build/spark-sharkode.exe ./Windows` | 在 macOS 或 Linux 交叉编译 |
| Android 9+ ARM64 | `bash Android/build-preview.sh` | JDK 17、Android SDK 35、Build Tools 35.0.0、NDK；设置 `ANDROID_HOME` 和 `ANDROID_NDK_HOME`，使用 `~/.android/debug.keystore` 调试签名 |
| iOS 17+ | `bash Tools/build-ios.sh` | 完整 Xcode 和 XcodeGen；打开生成的工程，选择签名团队后在真机运行 |

Windows 默认使用自适应 JPEG。可选用支持 `gfxcapture` 和 `h264_mf` 的受信任 FFmpeg，将其放在程序旁的 `media/spark-sharkode-video.exe`，构建时添加 `-ldflags="-X main.captureHelperSHA=文件的64位小写SHA256值"`。未配置、校验不通过或编码失败时使用 JPEG。

## 客户端在线更新

没有「检查更新」入口的旧版需要先手动安装一次新版。打开「检查更新」，填写中转服务器的 HTTPS 地址（不带 `/admin/`），不需要密钥。勾选「记住地址」并成功检查后，启动时会自动检查，但不会静默安装。

| 平台 | 确认更新后 |
| --- | --- |
| macOS | 打开校验过的 DMG，退出旧版，将新应用拖入「应用程序」替换 |
| Windows | 停止共享，备份并替换程序，关闭后重新打开；目录不可写时可「另存新版」 |
| Android | 核对应用标识、版本和签名证书，交给系统安装器确认。升级包必须与已安装版本使用同一签名证书 |
| iOS | 打开签名清单指定的 App Store 或 TestFlight 页面，不分发 IPA |

### 发布新版本

1. 在构建机把 `Update/version.txt` 改为更高的 `x.y.z`，按上表重新构建目标平台。Mac 使用 `bash Tools/build-mac-dmg.sh` 直接生成 DMG。正式分发前先完成对应平台的正式签名，再签版本清单。
2. 在项目根目录按目标平台执行对应命令。Intel Mac 将 `darwin-arm64` 改为 `darwin-amd64`；iOS 的 `IOS_STORE_URL` 使用自己的商店或内测链接。

```bash
go run ./Tools/release sign -target darwin-arm64 -file build/spark-sharkode.dmg -notes "更新说明"
go run ./Tools/release sign -target windows-amd64 -file build/spark-sharkode.exe -notes "更新说明"
go run ./Tools/release sign -target android-arm64 -file build/spark-sharkode.apk -notes "更新说明"
go run ./Tools/release sign -target ios -store "$IOS_STORE_URL" -notes "更新说明"
```

3. 后台选择「客户端更新 → 发布版本」，先选 `build/` 下生成的 JSON 清单，再选对应安装包（iOS 只选清单）。服务端和客户端都校验 Ed25519 签名，下载包还会核对大小和 SHA-256。每个平台只提供最新版本；下架会停止新下载，不会卸载已安装的版本。更改安装包或说明必须提高版本号。

**发布私钥只留在构建机**：请安全备份 `~/.config/spark-sharkode/publisher.key`，不要上传到后台或放进仓库。可用 `SPARK_SHARKODE_SIGNING_KEY` 指定私钥文件路径。服务端和客户端内置的是 `Update/release.pub`，更换公钥后旧客户端无法验证新签名。

## 连接

1. 在被控电脑上打开应用。Mac 选择「共享这台 Mac」并按提示授权屏幕录制和辅助功能；Windows 会打开本机控制页，请保留页面。填写中转地址和密钥，点击「开启共享」。
2. 在另一台 Mac 上选择「控制电脑」，或打开手机应用。扫码或粘贴完整的 `spark-sharkode://` 链接，点击「连接」。链接含本次会话密钥，5 分钟内仅能使用一次，请勿转发。控制端无需服务器密钥。
3. 从画面菜单选择显示器或窗口。状态栏显示连接方式和分辨率。若网络限制直连，可在配对前选择「仅使用中转」。
4. 点击「停止共享」或「断开」结束本次授权。移动端进入后台会断开。网络瞬断会自动尝试恢复，单次配对最长 8 小时。
