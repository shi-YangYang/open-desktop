import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'
import { platforms, targets, type Manifest, type Release, type Target } from '../model'

const maxPackage = 256 * 1024 * 1024
export const packageTypes = targets.map(target => platforms[target].ext).filter(Boolean)

// Match the canonical x.y.z format and bounds in Update.Number.
export function validVersion(version: string): boolean {
  const parts = version.split('.')
  return parts.length === 3 && version !== '0.0.0' && parts.every((part, index) => {
    const value = Number(part)
    return Number.isInteger(value) && value >= 0 && String(value) === part && value <= (index ? 999 : 2099)
  })
}

// The repository rechecks both the signature and the live version on commit.
export function versionIssue(next: Manifest, current?: Release) {
  if (next.version !== current?.manifest.version) return ''
  if (current.live) return '此版本已在架，无需重复上传。'
  if (next.signature !== current.manifest.signature) return '同版本重新上架须使用原签名清单。内容有变请换用其他版本号。'
  return ''
}

export function releaseName(target: Target, version = '版本号') {
  return `open-desktop-${version}-${target}${platforms[target].ext}`
}

export type ReleaseFiles = {
  manifest?: { file: File; data: Manifest }
  installer?: File
  mismatch?: string
}
export type Selection = Partial<Record<Target, ReleaseFiles>>

async function readManifest(file: File): Promise<Manifest> {
  if (file.size > 16 * 1024) throw new Error('签名清单不能超过 16 KiB。')
  const m = JSON.parse(await file.text())
  if (m?.product !== 'spark-sharkode' || typeof m.target !== 'string' || !Object.hasOwn(platforms, m.target)
    || !m.signature || typeof m.signature !== 'string' || typeof m.version !== 'string'
    || (m.notes !== undefined && typeof m.notes !== 'string')) throw new Error('请选择 Release 生成的在线更新清单。')
  if (!validVersion(m.version)) throw new Error('清单中的版本号无效。')
  if (m.target === 'ios') {
    if (typeof m.store !== 'string' || !m.store) throw new Error('iOS 清单缺少商店链接。')
  } else if (!Number.isInteger(m.size) || m.size <= 0 || m.size > maxPackage || !/^[a-f0-9]{64}$/.test(m.sha256)) {
    throw new Error('更新清单缺少有效的安装包大小或校验值。')
  }
  return m
}

// Bound memory while checking the selected pairs, even for a full release.
async function packageIssue(installer: File, m: Manifest, signal: AbortSignal) {
  if (installer.size !== m.size) return '安装包大小与清单不符，请选择同一版本的文件。'
  const hash = sha256.create()
  const chunk = 1024 * 1024
  for (let offset = 0; offset < installer.size; offset += chunk) {
    signal.throwIfAborted()
    hash.update(new Uint8Array(await installer.slice(offset, offset + chunk).arrayBuffer()))
  }
  return bytesToHex(hash.digest()) === m.sha256 ? '' : '安装包内容与签名清单不匹配，请重新选择。'
}

// File order and local filenames need not match the multipart wire order.
// A second selection can fill a missing slot or replace a mismatched file.
export async function selectFiles(files: File[], current: Selection, signal: AbortSignal, only?: Target) {
  const picked: Selection = {}
  for (const file of files) {
    const name = file.name.toLowerCase()
    if (name.endsWith('.json')) {
      const data = await readManifest(file)
      if (only && data.target !== only) throw new Error(`清单不属于 ${platforms[only].name}，请核对系统。`)
      const row = picked[data.target] ??= {}
      if (row.manifest) throw new Error(`${platforms[data.target].name} 只能选择一份在线更新清单。`)
      row.manifest = { file, data }
    } else {
      const target = targets.find(t => platforms[t].ext && name.endsWith(platforms[t].ext))
      if (!target || (only && only !== target)) throw new Error(`不支持此文件：${file.name}`)
      const row = picked[target] ??= {}
      if (row.installer) throw new Error(`${platforms[target].name} 只能选择一个安装包。`)
      if (!file.size || file.size > maxPackage) throw new Error('安装包不能为空或超过 256 MiB。')
      row.installer = file
    }
  }
  for (const target of targets) {
    if (!picked[target]) continue
    const pair = { ...current[target], ...picked[target] }
    const { installer, manifest } = pair
    pair.mismatch = installer && manifest ? await packageIssue(installer, manifest.data, signal) : ''
    picked[target] = pair
  }
  return picked
}
