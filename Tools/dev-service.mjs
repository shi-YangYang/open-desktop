import { randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'

async function bundleAdmin(run, env, out, watch) {
  const root = resolve('Cloud/admin')
  if (!existsSync(`${root}/node_modules/esbuild/package.json`)) {
    const args = ['--prefix', 'Cloud/admin', 'ci', '--prefer-offline', '--no-audit', '--no-fund']
    if (process.env.npm_execpath) run(process.execPath, [process.env.npm_execpath, ...args], { env })
    else if (process.platform === 'win32') run('cmd.exe', ['/d', '/c', 'npm', ...args], { env })
    else run('npm', args, { env })
  }
  const { context } = createRequire(`${root}/package.json`)('esbuild')
  const build = await context({
    absWorkingDir: root,
    entryPoints: ['src/app.tsx', 'src/style.css'],
    outdir: resolve(out),
    bundle: true,
    target: 'es2022',
    logLevel: 'info',
    define: { 'process.env.NODE_ENV': '"development"' },
  })
  try {
    await build.rebuild()
    if (watch) await build.watch()
    return build
  } catch (error) {
    await build.dispose()
    throw error
  }
}

export async function service({ run, launch, out, buildOnly, web, port }) {
  // Do not carry a deployed service's keys, listener or release store into local development.
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^SPARK_SHARKODE_/i.test(key)))
  const file = `${out}/spark-sharkode-relay${process.platform === 'win32' ? '.exe' : ''}`
  mkdirSync(out, { recursive: true })
  run('go', ['build', ...(web ? ['-tags', 'sparkdev'] : []), '-o', file, './Cloud'], { env })
  const build = web ? await bundleAdmin(run, env, out, !buildOnly) : null
  let session
  try {
    if (buildOnly) {
      console.log(`仅构建：${file}`)
      return
    }
    session = mkdtempSync(`${out}/session-`)
    const key = name => {
      const value = randomBytes(32).toString('hex')
      const path = `${session}/${name}.key`
      writeFileSync(path, value, { mode: 0o600 })
      console.log(`${name === 'admin' ? '管理' : '中转'}密钥文件：${path}`)
      return value
    }
    env.SPARK_SHARKODE_ADDR = `127.0.0.1:${port}`
    env.SPARK_SHARKODE_KEY = key('relay')
    env.SPARK_SHARKODE_RELEASE_DIR = resolve(out, 'releases')
    if (web) {
      env.SPARK_SHARKODE_ADMIN_KEY = key('admin')
      // Only explicitly configured test app credentials reach the dev relay.
      for (const name of ['PUBLIC_URL', 'DINGTALK_CLIENT_ID', 'DINGTALK_CLIENT_SECRET']) {
        const value = process.env[`SPARK_SHARKODE_DEV_${name}`]
        if (value) env[`SPARK_SHARKODE_${name}`] = value
      }
    }
    console.log(`本地地址：http://${env.SPARK_SHARKODE_ADDR}${web ? '/admin/' : '/health'}（Ctrl+C 停止）`)
    await launch(file, env)
  } finally {
    if (session) rmSync(session, { recursive: true, force: true })
    await build?.dispose()
  }
}
