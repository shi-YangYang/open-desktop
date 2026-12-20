import type { Manifest, Release } from '../model'

// Match the canonical x.y.z format and bounds in Update.Number.
function validVersion(version: string): boolean {
  const parts = version.split('.')
  return parts.length === 3 && version !== '0.0.0' && parts.every((part, index) => {
    const value = Number(part)
    return Number.isInteger(value) && value >= 0 && String(value) === part && value <= (index ? 999 : 2099)
  })
}

// This preview avoids sending a large package for a known conflict. The
// repository still checks both the signature and current release on commit.
export function versionIssue(next: Manifest, current?: Release) {
  if (!validVersion(next.version)) return '版本号无效，请选择发布工具生成的清单。'
  if (next.version !== current?.manifest.version) return ''
  if (current.live) return '此版本已在架，无需重复上传。'
  if (next.signature !== current.manifest.signature) return '同版本重新上架须使用原签名清单。内容有变请换用其他版本号。'
  return ''
}
