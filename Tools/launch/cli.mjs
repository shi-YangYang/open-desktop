import { spawn, spawnSync } from 'node:child_process'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { ios } from './ios.mjs'
import { android } from './android.mjs'
import { service } from './service.mjs'
import { buildFrontend } from './web.mjs'

process.chdir(fileURLToPath(new URL('../../', import.meta.url)))
const mac = process.platform === 'darwin'
const appleSilicon = mac && process.arch === 'arm64'
const windows = process.platform === 'win32'
const linux = process.platform === 'linux'
const ubuntuX64 = linux && process.arch === 'x64'
// Keep runtime credentials away from compilers, npm dependencies and clients.
const buildEnv = Object.fromEntries(Object.entries(process.env)
  .filter(([key]) => !/^(SPARK_SHARKODE_|ANDROID_KEYSTORE_|ANDROID_KEY_)/i.test(key)))

function choices(prod) {
  return [
    ['macos',   'macOS 桌面端 · Apple 芯片', appleSilicon ? '构建并运行' : '需要 Apple 芯片 Mac'],
    ['windows', 'Windows x64 桌面端', windows ? '构建并运行' : '仅交叉编译'],
    ['android', 'Android ARM64', windows ? '需要 macOS 或 Linux 的 Bash 工具链' : '安装并启动'],
    ['ios',     'iOS 真机', mac ? (prod ? 'Release 构建并安装到指定 iPhone' : '生成并打开 Xcode 工程') : '需要 macOS 和完整 Xcode'],
    ['web',     'Web 管理后台 + 中转', prod ? '内嵌正式前端' : '监听前端改动'],
    ['relay',   '仅中转服务', prod ? '不启用管理后台' : '本机调试'],
    ['ubuntu',  'Ubuntu x64 桌面端', ubuntuX64 ? '构建并运行' : '仅交叉编译'],
  ]
}

function list(targets, title) {
  console.log(`Open Desktop · 选择${title}目标`)
  targets.forEach(([id, name, action], i) => console.log(`  ${i + 1}. ${id.padEnd(8)} ${name}（${action}）`))
}

async function choose(targets, title) {
  list(targets, title)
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
function run(cmd, args, { capture = false, env = buildEnv } = {}) {
  const result = spawnSync(cmd, args, { env, encoding: 'utf8', stdio: capture ? 'pipe' : 'inherit' })
  if (result.error?.code === 'ENOENT') throw new Error(`找不到 ${cmd}，请检查开发工具和 PATH`)
  if (result.error) throw result.error
  if (result.status !== 0) {
    throw new Error(result.stderr?.trim() || result.stdout?.trim() || `${cmd} 退出：${result.signal ?? result.status}`)
  }
  return result.stdout?.trim()
}

function launch(file, env = buildEnv) {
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

async function main(mode) {
  const prod = mode === 'prod'
  const title = prod ? '生产' : '开发'
  const targets = choices(prod)
  const flags = prod ? [] : ['--dev']
  const { positionals, values } = parseArgs({
    allowPositionals: true,
    options: {
      help: { type: 'boolean', short: 'h' },
      list: { type: 'boolean' },
      'build-only': { type: 'boolean' },
      arch: { type: 'string' },
      port: { type: 'string' },
      device: { type: 'string' },
    },
  })
  if (values.list || values.help) {
    list(targets, title)
    const device = prod ? 'Android序列号或iOS设备UDID' : 'Android序列号'
    console.log(`npm run ${mode} -- [目标] [--build-only] [--device ${device}] [--port 本机端口]`)
    return
  }
  if (positionals.length > 1) throw new Error(`一次只能选择一个${title}目标`)
  const input = (positionals[0] ?? await choose(targets, title)).toLowerCase()
  if (['', '0', 'q', 'quit'].includes(input)) return
  const aliases = new Map([['mac', 'macos'], ['darwin', 'macos'], ['win', 'windows'], ['win32', 'windows'], ['linux', 'ubuntu']])
  const target = targets.find(([id], i) => id === (aliases.get(input) ?? input) || String(i + 1) === input)
  if (!target) throw new Error(`未知目标。运行 npm run ${mode} -- --list 查看支持的系统`)
  const [id, name] = target
  const buildOnly = !!values['build-only']
  const { port, device } = values
  if (values.arch !== undefined && (id !== 'ubuntu' || values.arch !== 'amd64')) {
    throw new Error('--arch 仅用于 Ubuntu，只支持 x64（amd64）')
  }
  if (port !== undefined && (!['web', 'relay'].includes(id) || buildOnly || !/^[1-9]\d{0,4}$/.test(port) || +port > 65535)) {
    throw new Error('--port 仅用于启动 web 或 relay，范围为 1–65535')
  }
  const mobile = id === 'android' || (prod && id === 'ios')
  if (device !== undefined && (!mobile || buildOnly || !device.trim())) {
    throw new Error(prod ? '--device 仅用于启动 Android 或 iOS，需指定设备' : '--device 仅用于启动 Android，需指定 adb 设备序列号')
  }
  console.log(`${title}目标：${name}${buildOnly ? '（仅构建）' : ''}`)
  const out = prod ? 'build' : `build/dev/${id}`
  switch (id) {
    case 'macos':
      if (!appleSilicon) throw new Error('macOS 客户端仅支持 Apple 芯片，请在 Mac 上使用 arm64 版 Node.js')
      buildFrontend(run, 'panel', buildEnv)
      run('bash', ['Tools/build-mac.sh', ...flags])
      if (!buildOnly) await launch(`${out}/spark-sharkode.app/Contents/MacOS/spark-sharkode`)
      return
    case 'windows': {
      buildFrontend(run, 'panel', buildEnv)
      const file = `${out}/spark-sharkode.exe`
      run('go', ['run', './Tools/release', 'windows', ...flags])
      if (!windows || buildOnly) console.log(`仅构建：${file}（在 Windows x64 上运行）`)
      else await launch(file)
      return
    }
    case 'ubuntu': {
      buildFrontend(run, 'panel', buildEnv)
      run('go', ['run', './Tools/release', 'ubuntu', ...flags])
      const file = prod ? `${out}/ubuntu/amd64/spark-sharkode` : `${out}/spark-sharkode`
      if (!ubuntuX64 || buildOnly) console.log(`仅构建：${file}（在 Ubuntu x64 上运行）`)
      else await launch(file)
      return
    }
    case 'android':
      if (windows) throw new Error('Android 构建需要在 macOS 或 Linux 上使用 Bash 工具链')
      return android({ run, buildEnv, out, prod, buildOnly, device })
    case 'ios':
      if (!mac) throw new Error('iOS 需要在 Mac 上构建')
      return ios({ run, prod, buildOnly, device })
    case 'web':
    case 'relay':
      return service({ run, launch, buildEnv, out, prod, buildOnly, web: id === 'web', port })
  }
}

export async function start(mode) {
  try {
    await main(mode)
  } catch (error) {
    console.error(`启动失败：${error.message}`)
    process.exitCode = 1
  }
}
