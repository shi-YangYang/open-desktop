import type { Manifest, Release } from '../model'

// Match Update.Number: three decimal components, not a text sort (1.10 > 1.9).
function versionNumber(version: string): number {
  const parts = version.split('.')
  if (parts.length !== 3) return 0
  let code = 0
  for (const [index, part] of parts.entries()) {
    const value = Number(part)
    if (!Number.isInteger(value) || value < 0 || String(value) !== part || value > (index ? 999 : 2099)) return 0
    code = code * 1000 + value
  }
  return code
}

// This preview avoids sending a large package for a known conflict. The
// repository still checks both the signature and current release on commit.
export function versionIssue(next: Manifest, current?: Release) {
  const version = versionNumber(next.version)
  if (!version) return '版本号无效，请选择发布工具生成的清单。'
  if (!current) return ''
  const previous = versionNumber(current.manifest.version)
  if (version < previous) return '版本低于已发布的 v' + current.manifest.version + '，请选择更高版本。'
  if (version > previous) return ''
  if (current.live) return '此版本已在架，无需重复上传。'
  if (next.signature !== current.manifest.signature) return '同版本重新上架须使用原签名清单，内容有变请提升版本号。'
  return ''
}
