import { existsSync, readdirSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'

function androidEnv() {
  const sdk = process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT ||
    join(homedir(), process.platform === 'darwin' ? 'Library/Android/sdk' : 'Android/Sdk')
  const root = join(sdk, 'ndk')
  const versions = existsSync(root) ? readdirSync(root).filter(v => /^\d+(\.\d+)+$/.test(v)) : []
  const version = versions.includes('27.1.12297006') ? '27.1.12297006' :
    versions.sort((a, b) => a.localeCompare(b, 'en', { numeric: true })).at(-1)
  const ndk = process.env.ANDROID_NDK_HOME || (version && join(root, version))
  if (!existsSync(sdk)) throw new Error('找不到 Android SDK，请设置 ANDROID_HOME')
  if (!ndk || !existsSync(ndk)) throw new Error('找不到 Android NDK，请设置 ANDROID_NDK_HOME')
  return { ...process.env, ANDROID_HOME: sdk, ANDROID_NDK_HOME: ndk }
}

export function android({ run, out, device, buildOnly }) {
  const env = androidEnv()
  const adb = (...args) => run(join(env.ANDROID_HOME, 'platform-tools/adb'), args, { capture: true, env })
  let serial = device || env.ANDROID_SERIAL
  if (!buildOnly) {
    const online = adb('devices').split(/\r?\n/).filter(line => /\s+device$/.test(line)).map(line => line.split(/\s+/)[0])
    if (!serial && online.length === 1 && /^emulator-\d+$/.test(online[0])) serial = online[0]
    if (!online.includes(serial)) {
      throw new Error(`请启动一个 ARM64 模拟器，或用 --device 指定在线设备。当前在线：${online.join(', ') || '无'}`)
    }
    if (!adb('-s', serial, 'shell', 'getprop', 'ro.product.cpu.abilist').split(',').includes('arm64-v8a')) {
      throw new Error('该设备不支持 arm64-v8a，请选择 ARM64 设备')
    }
  }
  run('bash', ['Android/build-preview.sh', '--dev'], { env })
  if (buildOnly) return
  console.log(`安装开发版到 ${serial}`)
  console.log(adb('-s', serial, 'install', '-r', '-t', `${out}/spark-sharkode.apk`))
  const result = adb('-s', serial, 'shell', 'am', 'start', '-W', '-n', 'app.spark_sharkode.mobile.dev/app.spark_sharkode.mobile.Main')
  if (!/^Status: ok\s*$/m.test(result)) throw new Error(result || 'Android 未返回成功启动状态')
  console.log(result)
}
