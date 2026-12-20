import { resolve } from 'node:path'

export function ios({ run, prod, buildOnly, device }) {
  try {
    run('xcrun', ['--sdk', 'iphoneos', '--show-sdk-path'], { capture: true })
  } catch {
    throw new Error('需要完整 Xcode 和 iOS SDK，请在 Xcode 的 Locations 中选中命令行工具')
  }
  try {
    run('/usr/bin/which', ['xcodegen'], { capture: true })
  } catch {
    throw new Error('请安装 XcodeGen 并将 xcodegen 加入 PATH')
  }
  if (!prod) {
    run('bash', ['Tools/build-ios.sh', '--dev'])
    if (!buildOnly) {
      run('open', ['Mobile/ios/spark-sharkode.xcworkspace'])
      console.log('在 Xcode 选择签名团队和 iPhone，按 ⌘R 运行。')
    }
    return
  }

  const id = device || process.env.IOS_DEVICE_UDID
  const team = process.env.DEVELOPMENT_TEAM
  if (!buildOnly && (!id || !team)) {
    throw new Error('请设置 DEVELOPMENT_TEAM，用 --device 或 IOS_DEVICE_UDID 指定 iPhone。仅构建可用 --build-only。')
  }
  run('bash', ['Tools/build-ios.sh'])
  const derived = resolve('build/ios/DerivedData')
  run('xcodebuild', [
    '-workspace', 'Mobile/ios/spark-sharkode.xcworkspace', '-scheme', 'spark-sharkode',
    '-configuration', 'Release', '-derivedDataPath', derived,
    '-destination', buildOnly ? 'generic/platform=iOS' : `platform=iOS,id=${id}`,
    buildOnly ? 'CODE_SIGNING_ALLOWED=NO' : `DEVELOPMENT_TEAM=${team}`, 'build',
  ])
  const app = `${derived}/Build/Products/Release-iphoneos/spark-sharkode.app`
  if (buildOnly) return console.log(`仅构建（未签名）：${app}`)
  run('xcrun', ['devicectl', 'device', 'install', 'app', '--device', id, app])
  run('xcrun', ['devicectl', 'device', 'process', 'launch', '--device', id, 'app.spark-sharkode.mobile'])
}
