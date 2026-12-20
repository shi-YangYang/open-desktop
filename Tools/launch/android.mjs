import { existsSync, readdirSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'

function androidEnv(buildEnv, prod) {
  const sdk = process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT ||
    join(homedir(), process.platform === 'darwin' ? 'Library/Android/sdk' : 'Android/Sdk')
  const root = join(sdk, 'ndk')
  const versions = existsSync(root) ? readdirSync(root).filter(v => /^\d+(\.\d+)+$/.test(v)) : []
  const preferred = prod ? '29.0.14206865' : '27.1.12297006'
  const version = versions.includes(preferred) ? preferred :
    versions.sort((a, b) => a.localeCompare(b, 'en', { numeric: true })).at(-1)
  const ndk = process.env.ANDROID_NDK_HOME || (version && join(root, version))
  if (!existsSync(sdk)) throw new Error('找不到 Android SDK，请设置 ANDROID_HOME')
  if (!ndk || !existsSync(ndk)) throw new Error('找不到 Android NDK，请设置 ANDROID_NDK_HOME')
  return { ...buildEnv, ANDROID_HOME: sdk, ANDROID_NDK_HOME: ndk }
}

export function android({ run, buildEnv, out, prod, device, buildOnly }) {
  const env = androidEnv(buildEnv, prod)
  const sign = process.env.ANDROID_KEYSTORE_PATH || process.env.ANDROID_KEYSTORE_BASE64
  if (prod && !buildOnly && !sign) {
    throw new Error('启动正式版需要 Android 发布签名，请配置 ANDROID_KEYSTORE_PATH 或 ANDROID_KEYSTORE_BASE64。仅构建可用 --build-only。')
  }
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
  const apk = `${out}/spark-sharkode.apk`
  run('bash', ['Android/build-preview.sh', prod ? '--unsigned' : '--dev'], { env })
  if (prod) {
    const unsigned = `${out}/spark-sharkode-unsigned.apk`
    if (!sign) return console.log(`仅构建（未签名）：${unsigned}`)
    const signing = { ...env }
    for (const name of ['ANDROID_KEYSTORE_PATH', 'ANDROID_KEYSTORE_BASE64', 'ANDROID_KEYSTORE_PASSWORD', 'ANDROID_KEY_ALIAS', 'ANDROID_KEY_PASSWORD']) {
      if (process.env[name]) signing[name] = process.env[name]
    }
    run('bash', ['Tools/ci/sign-android.sh', unsigned, apk], { env: signing })
    console.log(`已签名：${apk}`)
  }
  if (buildOnly) return
  console.log(`安装${prod ? '生产版' : '开发版'}到 ${serial}`)
  console.log(adb('-s', serial, 'install', '-r', ...(prod ? [] : ['-t']), apk))
  const pkg = prod ? 'app.spark_sharkode.mobile' : 'app.spark_sharkode.mobile.dev'
  const result = adb('-s', serial, 'shell', 'am', 'start', '-W',
    '-a', 'android.intent.action.MAIN', '-c', 'android.intent.category.LAUNCHER', '-n', `${pkg}/app.spark_sharkode.mobile.Main`)
  if (!/^Status: ok\s*$/m.test(result)) throw new Error(result || 'Android 未返回成功启动状态')
  console.log(result)
}
