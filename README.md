<img src="Shared/Web/spark-sharkode.svg" width="88" alt="">

# spark-sharkode

在获得授权的设备间共享桌面。Windows 和 Mac 都能作为主控或被控端，Android、iPhone 和 iPad 用作主控。初次连接用一次性配对码，常用电脑可由双方确认绑定。

## 目录

[开发环境](#开发环境) · [生产环境](#生产环境) · [启动中转服务](#启动中转服务) · [P2P 直连](#p2p-直连) · [Web 管理后台](#web-管理后台) · [钉钉登录](#钉钉登录) · [构建客户端](#构建客户端) · [客户端在线更新](#客户端在线更新) · [GitHub Actions](#github-actions) · [本地发布](#本地发布) · [连接](#连接)

## 开发环境

安装 Node.js 20+、npm 和 Go 1.26.2+，在项目根目录运行：

```sh
npm run dev
```

输入编号或名称选择目标，回车退出。也可以直接运行下面的命令。Web 和 Windows 首次开发构建会自动在根目录安装前端依赖。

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

Web 和中转仅监听 `127.0.0.1`，每次启动生成临时密钥。登录后台时复制终端所示 `admin.key` 文件的内容。按 Ctrl+C 停止并清理临时密钥。本地更新数据放在 `build/dev/web/releases/`，不使用生产发布目录。客户端联调仍需受信任的 HTTPS 地址。可以在[构建客户端](#构建客户端)所述的 `.env` 中预设。

## 生产环境

在项目根目录运行 `npm run prod`，按编号或名称选择与开发版相同的六个目标。默认先构建再启动，`--build-only` 只构建。此命令只操作本机或指定的设备，不部署、不推送，也不创建 GitHub Release。

```sh
npm run prod                        # 交互选择
npm run prod:mac                    # 也可用 npm run prod -- mac
npm run prod:windows -- --build-only
npm run prod:android -- --device SERIAL
npm run prod:ios -- --device UDID
npm run prod:web -- --port 48701
npm run prod:relay
```

- 客户端从根目录 `.env` 读取 `SPARK_SHARKODE_PUBLIC_URL`，正式产物位于 `build/`。Mac 使用优化构建，Windows 在非 Windows 主机上只交叉编译。
- Android 安装正式包需要原发布证书。设置本机 `ANDROID_KEYSTORE_PATH` 或沿用 CI 的 `ANDROID_KEYSTORE_BASE64`，并提供 `ANDROID_KEYSTORE_PASSWORD`、`ANDROID_KEY_ALIAS`，密钥密码不同时再设 `ANDROID_KEY_PASSWORD`。没有签名时可用 `--build-only` 生成未签名 APK，不回退到调试证书。默认只自动选择唯一在线的 ARM64 模拟器。
- iOS 需要完整 Xcode、XcodeGen、本机已配置的签名和 `DEVELOPMENT_TEAM`。用 `--device` 或 `IOS_DEVICE_UDID` 指定已配对的 iPhone，构建 Release 后安装启动；`--build-only` 仅编译未签名真机应用。
- 服务端使用下节导出的环境变量，不生成临时密钥。`prod:web` 需要中转和管理密钥，构建并内嵌管理台；`prod:relay` 只需中转密钥，不启用管理台和更新。默认监听 `127.0.0.1:48700`，可设 `SPARK_SHARKODE_ADDR`，传 `--port` 时改为指定的本机回环端口。

## 启动中转服务

在服务器安装 Go 1.26.2 或更高版本。服务器与被控电脑使用同一个中转密钥，管理后台使用独立的管理密钥。两者均可用 **4～8 位可见 ASCII 字符**（包括以 0 开头的数字），也兼容原有至少 32 字节的长密钥。使用短密钥时，两个入口各自限制每分钟 5 次错误尝试。公网建议使用独立的随机长密钥，不要写进源码或配对消息。以下命令每运行一次生成一把长密钥：

```sh
openssl rand -hex 32
```

在项目根目录构建。下面用 Bash 读取密钥，不写入命令历史。

```bash
go build -trimpath -o build/spark-sharkode-relay ./Cloud
read -rsp '中转密钥: ' SPARK_SHARKODE_KEY; echo
read -rsp '管理密钥（留空则关闭后台和更新）: ' SPARK_SHARKODE_ADMIN_KEY; echo
export SPARK_SHARKODE_KEY SPARK_SHARKODE_ADMIN_KEY
export SPARK_SHARKODE_RELEASE_DIR="$PWD/data/releases"
./build/spark-sharkode-relay
```

默认监听 `127.0.0.1:48700`。将整个 HTTPS 域名反向代理到该地址，保留原始 `Host`（含非默认端口）、`Origin`、`Authorization`、`X-Spark-Session` 和 Cookie，允许 `/v1/preview/` 的 WebSocket 升级和长连接。`GET /health` 正常返回 204。客户端只接受系统信任的 HTTPS 证书。

不使用反向代理时，在启动前设置以下变量，客户端地址相应填写 `https://你的域名:8443`：

```bash
export SPARK_SHARKODE_ADDR=:8443
export SPARK_SHARKODE_CERT=/path/to/fullchain.pem
export SPARK_SHARKODE_TLS_KEY=/path/to/privkey.pem
```

**Ubuntu 独立服务器**：`Tools/deploy/` 提供 Nginx、systemd 和公网 IPv4 证书配置。安装脚本面向专用主机，需要先安装 Nginx，将支持 IP 证书的 Certbot 安装在 `/opt/spark-sharkode/certbot/`，并在 `/etc/spark-sharkode/relay.env` 配置服务地址、两种密钥及持久目录。仅允许 root 读取该文件。开放 TCP 80 用于证书验证、TCP 443 用于 HTTPS/WSS、UDP 443 用于 STUN。`spark-renew.timer` 每 6 小时检查一次短期证书，到期前自动续签并重载 Nginx。

## P2P 直连

两端都主动连接中转服务，**被控电脑不需要做端口映射，也不需要另装内网穿透工具**。先通过加密中转显示画面，再尝试 WebRTC 直连。直连成功后，信令连接仍会保留；直连失败或中断，画面和操作可以走中转。重启中转服务需重新配对。使用 Ctrl+C 或 SIGTERM 停止时，会先结束远控和配对，再给进行中的 HTTP 请求最多 12 秒收尾；大文件发布请等后台确认成功后再重启。

- 取消「仅使用中转」，在控制端看画面上方的「直连」或「中转」，这才是本次连接的实际路径。
- 跨网络使用时，建议在**中转服务器**启动项目自带的 STUN 服务，放行与 HTTPS 对外端口同号的 **UDP**。例如客户端内置 `https://desk.example.org:8443`，HTTPS 用 TCP 8443，STUN 用 UDP 8443：

```sh
SPARK_SHARKODE_STUN_ADDR=:8443 go run ./Cloud/cmd/stun
```

使用标准 HTTPS 端口时，UDP 端口相应为 443。普通 HTTP 反向代理不会转发 UDP；若使用 CDN、端口转发或 HTTP/3，请确认该域名和 UDP 端口实际到达 STUN 服务。STUN 帮助发现网络地址，不能保证任意两张网络都能直连。

## Web 管理后台

浏览器打开 `https://你的域名/admin/`，用管理密钥登录，有效期固定为 30 分钟，刷新不会延长。最后 5 分钟会提醒保存；管理登录与客户端钉钉登录相互独立。后台与中转服务共用一个程序，无需单独部署前端。

- **总览**：查看运行时间、连接数、双向实时速率及本次启动以来的中转流量。直连数据不计入中转流量。
- **远程会话**：按状态筛选会话，查看到期时间和中转流量。确认「结束」后撤销本次授权，再次连接需要重新配对。
- **设备权限**：按绑定关系设置能否连接、操作键鼠、同步剪贴板、传文件、收听系统声音及使用心跳续期。变更权限会断开该绑定的现有会话并取消临时授权。仅查看时关闭键鼠；文件、剪贴板和声音是独立开关。
- **仅允许已绑定设备**：一次性配对不套用某一条绑定的权限。企业先完成配对，再打开此限制；添加新电脑前需要临时恢复一次性邀请。
- **操作审计**：保留最近 512 条登录、配对、授权、会话、功能使用和管理操作记录。功能使用由客户端报告，不等于操作成功。日志不保存按键、剪贴板文本、文件名或音画内容。
- **设置 → 登录管理**：启用或关闭客户端钉钉登录、指定企业 ID、查看当前登录数量。后台管理员仍使用管理密钥。
- **设置 → 客户端更新**：按平台发布、下架版本。安装包和版本索引保存在 `SPARK_SHARKODE_RELEASE_DIR`（默认 `data/releases`），请使用持久目录，只由一个服务实例写入。更新清单和安装包可匿名下载，不要上传私密文件。

单个安装包最大 256 MiB。使用反向代理时，为 `/v1/admin/releases` 放宽上传限制（如 Nginx 的 `client_max_body_size 260m;`），为上传和下载预留足够的超时时间，服务端最长允许 13 分钟。选择签名清单后，后台会对照该平台最新版本，提示重复发布、降级或同版本清单冲突。上传时可查看进度并停止传输；进入服务端验证后请等待结果，连接中断时先核对版本列表。

客户端下载安装包时，若已收到部分数据、服务器支持续传，传输中断或连续 30 秒未收到数据时会在同一次下载中尝试恢复，最多两次，总时限 12 分钟。反向代理应保留 `ETag`、`Accept-Ranges` 和 `Content-Range`，并允许 `Range` / `If-Range` 请求。下载结束后仍会核验完整安装包；取消、校验失败或退出后，需要重新下载。

**修改界面**：管理台（`Cloud/admin/src/`）和 Windows 登录、更新界面（`Windows/panel/src/`）使用 React、TypeScript 和 [beUI](https://beui.dev/)，通用组件和样式放在 `Shared/Web/`。Windows 的视频解码与绘制独立于 React。发布界面改动时，在项目根目录执行：

```bash
npm ci
npm run build:web
go build -trimpath -o build/spark-sharkode-relay ./Cloud
```

日常开发使用 `npm run dev:web`，不改写 `Cloud/admin/dist/`。发布时一并提交 `Cloud/admin/dist/` 和 `Windows/panel/dist/` 中有变化的文件。后台界面随中转服务发布，Windows 界面需重新构建客户端。

## 钉钉登录

默认关闭。首次接入时，先部署支持钉钉的中转服务，再更新两端客户端，最后启用钉钉。

如果已经启用了上一版的 2 分钟登录策略，**先更新客户端，再更新中转服务**。新客户端兼容原来的短有效期，旧客户端不能识别 24 小时的续期结果。

1. 在钉钉开发者后台创建企业内部应用，启用浏览器登录，登记 HTTPS 回调地址，例如 `https://desk.example.org/v1/auth/dingtalk/callback`。使用 [钉钉浏览器授权](https://open-dingtalk.github.io/developerpedia/docs/develop/permission/token/browser/get_user_app_token_browser/) 的 `openid corpid` 范围，由服务端核对钉钉返回的企业 ID。
2. 在启动中转服务**之前**设置以下环境变量，并启用管理后台。公网地址只含协议、域名和可选端口，须与客户端使用的地址一致。应用密钥只给中转服务，勿写入客户端、仓库或代理日志。

```bash
export SPARK_SHARKODE_PUBLIC_URL=https://desk.example.org
export SPARK_SHARKODE_DINGTALK_CLIENT_ID=你的应用ClientID
read -rsp '应用 Client Secret: ' SPARK_SHARKODE_DINGTALK_CLIENT_SECRET; echo
export SPARK_SHARKODE_DINGTALK_CLIENT_SECRET
```

3. 打开「设置 → 登录管理」，确认回调地址，开启钉钉登录，填写**企业 ID（CorpId）**，保存并确认。CorpId 不是应用的 Client ID。切换登录要求或更换企业会断开现有会话、作废配对链接。
4. 打开客户端后会自动连接打包时指定的中转服务。按提示在系统浏览器完成钉钉授权，再把浏览器显示的 8 位确认码输入**同一客户端**。确认码仅限本次登录，须在发起登录后 5 分钟内使用。客户端显示本地确认截止时间，过期后会返回钉钉登录页。共享端和控制端分别验证，不能用登录代替配对。

登录有效期为 **24 小时**。客户端运行时每 5 分钟发送一次登录心跳，成功后有效期重置为当时起 24 小时，不累加。例如今天 09:00 登录、16:00 最后一次续期，则明天 16:00 到期。网络暂时不可用时会重试，失败不会延长有效期。过期后须重新登录。退出登录、企业策略变更或服务重启都会使原登录失效。登录续期不会延长配对链接的 5 分钟或单次远控的 8 小时有效期。

在「设置 → 登录与服务」可查看本机登录到期时间和续期状态。关闭客户端会停止心跳和远控，不等于退出登录。系统安全存储可用时，重开客户端会向原中转服务验证并续期；离线不能跳过验证。不会自动重新共享桌面。要清除登录，请在「设置」中退出登录。

服务端只持久化开关和 CorpId，文件为 `$SPARK_SHARKODE_RELEASE_DIR/dingtalk-policy.json`。请持久化该目录，并避免把授权回调的查询参数写入访问日志。

**开发联调**：`npm run dev:web` 不继承生产凭据。使用测试应用时，改用 `SPARK_SHARKODE_DEV_PUBLIC_URL`、`SPARK_SHARKODE_DEV_DINGTALK_CLIENT_ID` 和 `SPARK_SHARKODE_DEV_DINGTALK_CLIENT_SECRET`，将测试域名通过 HTTPS 代理到本地开发服务。

## 构建客户端

在项目根目录复制 `.env.example` 为 `.env`，填写中转服务的公开 HTTPS 地址，与服务端的 `SPARK_SHARKODE_PUBLIC_URL` 保持一致。例如：

```dotenv
SPARK_SHARKODE_PUBLIC_URL=https://desk.example.org:8443
```

打包时只读这一项，不会把整个 `.env`、中转密钥或钉钉凭据放进安装包。用户无需填写地址，登录、配对和检查更新都使用内置服务，不能通过旧设置或配对码更换。改地址后需重新打包。Git 只提交 `.env.example`，本机 `.env` 不提交。

正式构建未配置地址会停止；`npm run dev` 的客户端目标在地址留空时仍可手动选服。以下命令在项目根目录执行，输出位于 `build/`。

| 平台 | 命令 | 要求 |
| --- | --- | --- |
| macOS 14+ | `bash Tools/build-mac.sh` | Apple 命令行工具，默认本机临时签名 |
| Windows x64 | `go run ./Tools/release windows` | 可在 Windows 原生构建或在 macOS、Linux 交叉编译 |
| Android 9+ ARM64 | `bash Android/build-preview.sh` | JDK 17、Android SDK 35、Build Tools 35.0.0、NDK；设置 `ANDROID_HOME` 和 `ANDROID_NDK_HOME`，使用 `~/.android/debug.keystore` 调试签名 |
| iOS 17+ | `bash Tools/build-ios.sh` | 完整 Xcode 和 XcodeGen；打开生成的工程，选择签名团队后在真机运行 |

macOS 和 Windows 使用内置标题栏，可拖动顶部空白处、双击缩放或使用右上角的窗口按钮。Windows 需要 [WebView2 Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)，缺失时可选择改用系统浏览器。

Windows 默认尝试通过 WebView2 的 WebCodecs 编码 H.264，编码不可用或超时时自动改用自适应 JPEG。静止画面降低发送频率。可选用支持 `gfxcapture` 和 `h264_mf` 的受信任 FFmpeg，将其放在程序旁的 `media/spark-sharkode-video.exe`，构建时添加 `-capture-sha 文件的64位SHA256值`。仅校验通过的外部编码器会被优先使用。

## 客户端在线更新

没有「检查更新」入口的旧版需要先手动安装一次新版。登录后，打开左侧「设置 → 客户端更新」，点击「检查更新」。更新使用当前登录的中转服务。勾选「启动时检查更新」后立即保存偏好，下次进入客户端时会自动检查，但不会静默安装。

macOS、Windows 和 Android 下载时会显示进度，可在传输阶段选择「停止下载」。停止后清理临时包，保留版本信息方便重试。进入安装阶段后请按系统提示操作。

| 平台 | 确认更新后 |
| --- | --- |
| macOS | 打开校验过的 DMG，退出旧版，将新应用拖入「应用程序」替换 |
| Windows | 停止共享，备份并替换程序，关闭后重新打开；目录不可写时可「另存新版」 |
| Android | 核对应用标识、版本和签名证书，交给系统安装器确认。升级包必须与已安装版本使用同一签名证书 |
| iOS | 打开签名清单指定的 App Store 或 TestFlight 页面，不分发 IPA |

## GitHub Actions

PR 合并到 `main` 后，**CI** 会构建管理台和 Windows 界面，检查两处 `dist/` 是否同步，再构建中转、运行 Go 竞态测试和 Windows 测试、构建四个客户端。只关闭 PR 或直接推送不会触发这条流程。CI 使用测试地址，不需要发布密钥。

### 首次配置

1. 在仓库 **Settings → Secrets and variables → Actions → Variables** 添加 `SPARK_SHARKODE_PUBLIC_URL`，值为中转的公开 HTTPS 地址。发布时在临时工作区写入 `.env`，不要上传本机 `.env`。
2. 在 **Settings → Environments** 创建 `release`，将允许的分支限制为 `main`，在 **Environment secrets** 添加：

| Secret | 内容 |
| --- | --- |
| `SPARK_SHARKODE_PUBLISHER_KEY` | 与 `Update/release.pub` 配对的 `publisher.key` 文件内容，原本就是 Base64，不要再次编码 |
| `ANDROID_KEYSTORE_BASE64` | 固定的 Android 发布密钥库（JKS 或 PKCS12），将二进制文件转为单行 Base64 |
| `ANDROID_KEYSTORE_PASSWORD` | 密钥库密码 |
| `ANDROID_KEY_ALIAS` | 签名密钥别名 |
| `ANDROID_KEY_PASSWORD` | 密钥密码，与密钥库密码相同时可不设置 |

Android 覆盖安装必须沿用原签名证书。Windows EXE 未做 Authenticode 签名，Mac DMG 内的应用使用本机临时签名，未做 Apple 公证。升级清单的 Ed25519 签名不替代系统签名。

### 创建发布草稿

在 **Actions → Release → Run workflow** 选择 `main`，填写桌面版 `version`（如 `1.2.3`，标签为 `v1.2.3`）、可选的 `android_version` 和更新说明 `notes`。版本用 `x.y.z`，不加 `v`，不带前导零。Android 留空时跟随桌面版；例如单独填 `2.8.14` 时，APK 的 `versionName` 和签名清单均为 `2.8.14`，`versionCode` 为 `2008014`。版本只在本次构建生效，不改写仓库。

全部检查通过后，**Releases** 中会有一份草稿：Windows x64 EXE、Mac Apple Silicon 和 Intel 各一个 DMG、Android ARM64 APK、四个同名 `.json` 签名清单以及 `SHA256SUMS`。已有同名标签或草稿时不会覆盖。若传输中断，请先检查是否留下不完整草稿。

草稿不会自动公开，也不会推送到中转。确认附件后，按需在 GitHub 发布；要开启在线更新，在管理后台按平台先上传签名 JSON，再选择对应安装包。请提高要发布的平台版本号。

## 本地发布

1. 在构建机把 `Update/version.txt` 改为更高的 `x.y.z`，按上表重新构建目标平台。Mac 使用 `bash Tools/build-mac-dmg.sh` 直接生成 DMG。正式分发前先完成对应平台的正式签名，再签版本清单。
2. 在项目根目录按目标平台执行对应命令。Intel Mac 将 `darwin-arm64` 改为 `darwin-amd64`；iOS 的 `IOS_STORE_URL` 使用自己的商店或内测链接。

```bash
go run ./Tools/release sign -target darwin-arm64 -file build/spark-sharkode.dmg -notes "更新说明"
go run ./Tools/release sign -target windows-amd64 -file build/spark-sharkode.exe -notes "更新说明"
go run ./Tools/release sign -target android-arm64 -file build/spark-sharkode.apk -notes "更新说明"
go run ./Tools/release sign -target ios -store "$IOS_STORE_URL" -notes "更新说明"
```

3. 后台选择「设置 → 客户端更新 → 发布版本」，先选 `build/` 下生成的 JSON 清单，再选对应安装包（iOS 只选清单）。服务端和客户端都校验 Ed25519 签名，下载包还会核对大小和 SHA-256。每个平台只提供最新版本；下架会停止新下载，不会卸载已安装的版本。更改安装包或说明必须提高版本号。

**本地签名**：请安全备份 `~/.config/spark-sharkode/publisher.key`，不要上传到管理后台或提交到 Git。使用 Actions 时只在上述签名环境中配置密钥。可用 `SPARK_SHARKODE_SIGNING_KEY` 指定私钥文件路径。服务端和客户端内置的是 `Update/release.pub`，更换公钥后旧客户端无法验证新签名。

## 连接

1. 在被控电脑打开应用，连接中转服务，若已开启钉钉则先登录。选择「共享本机」，输入中转密钥后点「共享并绑定」。Mac 需授权屏幕录制和辅助功能。
2. 在另一台电脑或手机上选择「远程控制」。用手机扫描配对码，或粘贴完整的 `spark-sharkode://` 链接，再点「连接并绑定」（Android 为「开始远控」）。控制端不需要中转密钥。链接内含本次会话密钥，5 分钟内仅能使用一次，请勿转发。
3. 在「画面」菜单选择显示器或窗口。网络瞬断后 5 分钟内可自动重连。超过 5 分钟仍未接通，服务端会释放名额。已绑定设备可从列表重连，临时连接需重新配对。重连不会延长单次远控的 8 小时上限。
4. 在控制端点「结束本次」退出远控，不清除设备的免验证码时间。可在「设置」中退出登录。iOS 切到后台会断开。

**Android 临时切换应用**：默认保留连接最多 2 分钟，期间暂停画面、键鼠、声音和剪贴板。返回时重新核对原窗口；锁屏或超时会断开。扫码和选择文件最多等待 60 秒。可在「设置 → 切到后台保留连接」关闭此功能；开启暂停通知后，也可直接在通知中选择「结束全部远控」。

### 已绑定设备与心跳续期

在家里电脑上点「共享并绑定」，用自己的电脑或手机完成首次配对。绑定成功并连上后，这台设备 **24 小时内再次连接不需要验证码**。每次成功连接和远控期间每 5 分钟的有效心跳，都会把截止时间重置为当时起 24 小时后，不累加。刷新列表、设备待机或连接失败不会续期。

- **结束本次**：只退出当前远控。网络中断也会保留剩余时间。
- **断开连接**：在设备列表中操作，只结束所选设备的连接和心跳续期，保留绑定，不影响其他设备。
- **重新验证**：断开连接或超过 24 小时后，在被控电脑的设备列表中找到对应设备，点「查看验证码」。在控制端点「连接」，输入这组 8 位数字（5 分钟内可用一次）。成功连上后重新计时。设备验证码不是钉钉登录码或中转密钥。
- **解除绑定**：移除设备，再次使用需重新配对。

请同时更新中转和两端客户端。被控电脑需保持运行、登录和解锁；锁屏、停止共享、退出登录、关闭被控程序或重启中转会结束免验证码重连。管理员禁用心跳续期时只能连接本次。临时帮人操作时，可在 Windows「设置 → 本机共享」中选择「仅本次共享」，或在配对前取消绑定。

### Windows、Mac 和 Android 控制端

- **找设备**：按设备名或编号搜索，勾选「仅在线」排除离线和已停用的设备。电脑端还可筛选连接方向。电脑端始终显示进行中的连接和待处理的申请。
- **区分同名电脑**：Windows、Mac 点当前标签旁的铅笔；Android 点当前标签或长按其他标签。备注只保留到断开，留空保存即可恢复原名。
- **查找画面**：Windows 点「查找」，Mac 在「画面」里选「查找画面」，Android 点「画面」。可按显示器、窗口、应用名或标题筛选。搜索不会切换画面，点击结果才会切换。
- **避免误操作**：「暂停键鼠」只停用当前标签的新键鼠和文字输入，不会暂停画面或关闭已授权的剪贴板、文件和声音。「仅查看」不能在本地改为可控制。切换设备或窗口、原窗口失效及离线时会清除未发送的文字。
- **看清细节**：可将本地画面放大到适应窗口时的 4 倍，不改变发送分辨率。Windows 用中键拖动，或暂停键鼠后用滚轮缩放、左键平移。Mac 可捏合缩放，暂停键鼠后拖动平移。Android 用双指缩放和平移，点「缩放 → 适应窗口」还原。
- **专注**：收起侧栏或键盘，给画面腾出空间。点「还原」退出，Android 也可按返回键。Windows 的「全屏」仍提供缩放和暂停键鼠。Android 小屏横向默认收起快捷键和文字栏，点「键盘」展开。
- **网络详情**：点延迟和帧率读数查看趋势。状态看最近最多 5 次回报，图表和 P95 看最近 60 秒，同时列出 ≥150 毫秒的次数。延迟指操作通道往返时间，不是画面延迟；缺失的回报不按零计算。
- **连接用量**：网络详情里显示本次连接时长和累计接收量，重新连接后重新计数。只统计画面及附加通道的接收数据，不含发送和传输开销，不等于运营商计费流量。
- **快捷画质**：「省流」适合弱网，「平衡」适合动态画面，「阅读」适合文字但可能增加流量。长边和帧率上限分别为 1280 / 30、1920 / 60、2560 / 24。三档都保留当前编码。Mac 选择即生效，Windows 和 Android 需再点「应用」。不确定时选「自动」。

### 远控工具

- **多设备**：Windows、Mac、iOS 最多 6 个标签，Android 最多 4 个。新版本之间切换标签时暂停后台画面、声音和剪贴板，切回后重新核对原窗口。
- **画质**：画质、帧率和分辨率都选「自动」时，H.264 中转以动态画面 **1080p、60 FPS 及以上** 为目标。小窗口不放大，静止时减少发帧。短时抖动不立即降档，持续拥堵时优先降低码率。实际帧率取决于源画面、网络、编解码能力和显示器刷新率；手动设置优先，JPEG 兼容模式不以 60 FPS 为目标。
- **连接统计**：画面旁显示往返延迟、送显帧率和接收速率。Windows WebCodecs 和 Mac 自动中转最多每秒采样 72 次，给网络抖动留出余量；Windows 可选的 Media Foundation 编码器最高 60 FPS。Android 按本地提交给显示系统的画面计数，送显帧率不等于屏幕实际显示帧率。自动中转的 H.264 目标码率上限为 1.7 Mbps，编码器、关键帧和协议开销可能使实际流量超过该值。
- **键鼠**：点击画面后使用鼠标和快捷键。Mac、iOS 和 Android 可显式开启「外接键盘」转发组合键。中文等输入法文字使用输入框发送。系统保留按键和安全桌面不支持转发。
- **剪贴板、文件和声音**：Windows 手动共享时默认允许剪贴板和文件传输，系统声音按次开启；其他被控端需先勾选允许。企业设备仍受管理员权限限制。剪贴板只同步新文本，iOS 发送时需点粘贴。文件逐个确认，分块传输，SHA-256 校验通过后再另存。应用不设单文件大小上限，实际大小取决于双方文件系统和可用临时空间。声音仅共享系统输出，不采集麦克风。
- **Windows 虚拟显示器**：需要预先安装受信任且已签名的虚拟显示驱动。在「设置 → 本机共享 → 共享范围」选择独立输出，必要时临时扩展，结束时恢复。仅分享选中的虚拟屏，设备消失不会切换到实体屏；各显示器仍共用同一用户桌面和键盘焦点。
