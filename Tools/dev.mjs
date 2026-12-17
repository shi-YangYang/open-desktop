import { spawn, spawnSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { android } from './dev-android.mjs'
import { service } from './dev-service.mjs'

process.chdir(fileURLToPath(new URL('../', import.meta.url)))
const mac = process.platform === 'darwin'
const windows = process.platform === 'win32'
const targets = [
  ['macos',   'macOS 桌面端', mac ? '构建并运行' : '需要 macOS'],
  ['windows', 'Windows x64 桌面端', windows ? '构建并运行' : '仅交叉编译'],
  ['android', 'Android ARM64', windows ? '需要 macOS 或 Linux 的 Bash 工具链' : '安装并启动'],
  ['ios',     'iOS 真机', mac ? '生成并打开 Xcode 工程' : '需要 macOS 和完整 Xcode'],
  ['web',     'Web 管理后台 + 中转', '监听前端改动'],
  ['relay',   '仅中转服务', '本机调试'],
]

function list() {
  console.log('spark-sharkode · 选择开发目标')
  targets.forEach(([id, name, action], i) => console.log(`  ${i + 1}. ${id.padEnd(8)} ${name}（${action}）`))
}

async function choose() {
  list()
  process.stdout.write('输入编号或名称，回车或 q 退出：')
  const input = createInterface({ input: process.stdin })
  try {
    for await (const line of input) return line.trim()
    return ''
  } finally {
    input.close()
  }
}

// Keep arguments separate: device serials and paths must never become shell commands.
function run(cmd, args, { capture = false, env = process.env } = {}) {
  const result = spawnSync(cmd, args, { env, encoding: 'utf8', stdio: capture ? 'pipe' : 'inherit' })
  if (result.error?.code === 'ENOENT') throw new Error(`找不到 ${cmd}，请检查开发工具和 PATH`)
  if (result.error) throw result.error
  if (result.status !== 0) {
    throw new Error(result.stderr?.trim() || result.stdout?.trim() || `${cmd} 退出：${result.signal ?? result.status}`)
  }
  return result.stdout?.trim()
}

function launch(file, env = process.env) {
  return new Promise((resolve, reject) => {
    const child = spawn(file, [], { stdio: 'inherit', env })
    // The terminal and npm can both deliver Ctrl+C before the child closes.
    const stop = () => {
      if (!child.killed) child.kill('SIGTERM')
    }
    process.on('SIGINT', stop)
    process.on('SIGTERM', stop)
    child.once('error', reject)
    child.once('close', (code, signal) => {
      process.off('SIGINT', stop)
      process.off('SIGTERM', stop)
      if (code === 0 || child.killed || signal === 'SIGINT') resolve()
      else reject(new Error(`${file} 退出：${signal ?? code}`))
    })
  })
}

async function main() {
  const { positionals, values } = parseArgs({
    allowPositionals: true,
    options: {
      help: { type: 'boolean', short: 'h' },
      list: { type: 'boolean' },
      'build-only': { type: 'boolean' },
      port: { type: 'string' },
      device: { type: 'string' },
    },
  })
  if (values.list || values.help) {
    list()
    console.log('npm run dev -- [目标] [--build-only] [--device Android序列号] [--port 本机端口]')
    return
  }
  if (positionals.length > 1) throw new Error('一次只能选择一个开发目标')
  const input = (positionals[0] ?? await choose()).toLowerCase()
  if (['', '0', 'q', 'quit'].includes(input)) return
  const aliases = new Map([['mac', 'macos'], ['darwin', 'macos'], ['win', 'windows'], ['win32', 'windows']])
  const target = targets.find(([id], i) => id === (aliases.get(input) ?? input) || String(i + 1) === input)
  if (!target) throw new Error('未知目标。运行 npm run dev -- --list 查看支持的系统')
  const [id, name] = target
  const buildOnly = !!values['build-only']
  const port = values.port ?? '48700'
  if (values.port !== undefined && (!['web', 'relay'].includes(id) || buildOnly || !/^[1-9]\d{0,4}$/.test(port) || +port > 65535)) {
    throw new Error('--port 仅用于启动 web 或 relay，范围为 1–65535')
  }
  if (values.device !== undefined && (id !== 'android' || buildOnly || !values.device.trim())) {
    throw new Error('--device 仅用于启动 Android，需指定 adb 设备序列号')
  }
  console.log(`开发目标：${name}${buildOnly ? '（仅构建）' : ''}`)
  const out = `build/dev/${id}`
  switch (id) {
    case 'macos':
      if (!mac) throw new Error('macOS 客户端需要在 Mac 上构建')
      run('bash', ['Tools/build-mac.sh', '--dev'])
      if (!buildOnly) await launch(`${out}/spark-sharkode.app/Contents/MacOS/spark-sharkode`)
      return
    case 'windows': {
      const file = `${out}/spark-sharkode.exe`
      mkdirSync(out, { recursive: true })
      run('go', ['build', '-trimpath', '-ldflags=-H=windowsgui', '-o', file, './Windows'], {
        env: { ...process.env, GOOS: 'windows', GOARCH: 'amd64', CGO_ENABLED: '0' },
      })
      if (!windows || buildOnly) console.log(`仅构建：${file}（在 Windows x64 上运行）`)
      else await launch(file)
      return
    }
    case 'android':
      if (windows) throw new Error('Android 构建需要在 macOS 或 Linux 上使用 Bash 工具链')
      return android({ run, out, buildOnly, device: values.device })
    case 'ios':
      if (!mac) throw new Error('iOS 需要在 Mac 上构建')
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
      run('bash', ['Tools/build-ios.sh'])
      if (!buildOnly) {
        run('open', ['spark-sharkode.xcodeproj'])
        console.log('在 Xcode 选择签名团队和 iPhone，按 ⌘R 运行。')
      }
      return
    case 'web':
    case 'relay':
      return service({ run, launch, out, buildOnly, web: id === 'web', port })
  }
}

main().catch(error => {
  console.error(`启动失败：${error.message}`)
  process.exitCode = 1
})
