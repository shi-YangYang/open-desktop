import { randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { buildFrontend, bundleAdmin } from './web.mjs'

export async function service({ run, launch, buildEnv, out, prod, buildOnly, web, port }) {
  const file = `${out}/spark-sharkode-relay${process.platform === 'win32' ? '.exe' : ''}`
  mkdirSync(out, { recursive: true })
  if (prod) {
    if (!buildOnly && !process.env.SPARK_SHARKODE_KEY) throw new Error('请设置中转密钥 SPARK_SHARKODE_KEY')
    if (!buildOnly && web && !process.env.SPARK_SHARKODE_ADMIN_KEY) {
      throw new Error('请设置独立的管理密钥 SPARK_SHARKODE_ADMIN_KEY，或选择 relay 仅启动中转')
    }
    if (web) buildFrontend(run, 'admin', buildEnv)
    run('go', ['build', '-trimpath', '-o', file, './Cloud'])
    if (buildOnly) return console.log(`仅构建：${file}`)

    const env = { ...buildEnv }
    for (const [name, value] of Object.entries(process.env)) {
      if (/^SPARK_SHARKODE_(ADDR|KEY|CERT|TLS_KEY|ADMIN_KEY|RELEASE_DIR|PUBLIC_URL|DINGTALK_CLIENT_(ID|SECRET))$/i.test(name)) {
        env[name.toUpperCase()] = value
      }
    }
    if (!web) delete env.SPARK_SHARKODE_ADMIN_KEY
    if (port) env.SPARK_SHARKODE_ADDR = `127.0.0.1:${port}`
    console.log(`生产监听：${env.SPARK_SHARKODE_ADDR || '127.0.0.1:48700'}${web ? '/myadmin' : '/health'}（Ctrl+C 停止）`)
    return launch(file, env)
  }

  const env = { ...buildEnv }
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
    env.SPARK_SHARKODE_ADDR = `127.0.0.1:${port ?? '48700'}`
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
    console.log(`本地地址：http://${env.SPARK_SHARKODE_ADDR}${web ? '/myadmin' : '/health'}（Ctrl+C 停止）`)
    await launch(file, env)
  } finally {
    if (session) rmSync(session, { recursive: true, force: true })
    await build?.dispose()
  }
}
