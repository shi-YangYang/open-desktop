import { existsSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'

function npm(run, env, ...args) {
  if (process.env.npm_execpath) run(process.execPath, [process.env.npm_execpath, ...args], { env })
  else if (process.platform === 'win32') run('cmd.exe', ['/d', '/c', 'npm', ...args], { env })
  else run('npm', args, { env })
}

function install(run, env) {
  if (!existsSync('node_modules/esbuild/package.json') || !existsSync('node_modules/@noble/hashes/package.json')) {
    npm(run, env, 'ci', '--prefer-offline', '--no-audit', '--no-fund')
  }
}

export function buildFrontend(run, target, env) {
  install(run, env)
  npm(run, env, 'run', `build:${target}`)
}

export async function bundleAdmin(run, env, out, watch) {
  install(run, env)
  const { context } = createRequire(import.meta.url)('esbuild')
  const build = await context({
    absWorkingDir: resolve('Cloud/admin'),
    entryPoints: ['src/app.tsx', 'src/style.css'],
    outdir: resolve(out),
    bundle: true,
    loader: { '.svg': 'dataurl' },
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
