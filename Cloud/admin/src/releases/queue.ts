import { platforms, targets, type Release, type ReleaseUpload, type Target, type UploadProgress } from '../model'
import { validVersion, versionIssue, type Selection } from './preflight'

export type Progress = Partial<Record<Target, UploadProgress>>

// A Release can use a separate Android version. Group by the signed value so
// the administrator types each distinct version once, never inferred as input.
export function releasePlan(selection: Selection, releases: Release[], progress: Progress,
  inputs: Record<string, string>, batch: boolean) {
  const rows = targets.flatMap(target => {
    const files = selection[target]
    if (!files) return []
    const manifest = files.manifest?.data
    const previous = releases.find(item => item.manifest.target === target)
    const state = progress[target]
    const missing = !manifest ? '待选择在线更新清单'
      : platforms[target].ext && !files.installer ? '待选择安装包' : ''
    const live = previous?.live && previous.manifest.version === manifest?.version
      && previous.manifest.signature === manifest?.signature && previous.manifest.sha256 === manifest?.sha256
    const skip = batch && (state?.phase === 'done' || (!!live && !missing && !files.mismatch))
    const issue = files.mismatch || (manifest && !skip ? versionIssue(manifest, previous) : '')
    return [{ target, files, manifest, previous, state, missing, skip, issue }]
  })

  const versions = [...new Set(rows.flatMap(row => row.manifest ? [row.manifest.version] : []))]
  const fields = (versions.length ? versions : ['']).map((expected, index) => {
    const group = rows.filter(row => row.manifest?.version === expected)
    const name = group.map(row => platforms[row.target].name).join('、')
    const key = index ? expected : 'version'
    const label = versions.length > 1 ? name + ' 版本号' : '版本号'
    const value = inputs[key] ?? ''
    const version = value.trim().replace(/^v/i, '')
    const disabled = group.length > 0 && group.every(row => row.skip)
    const issue = !value.trim() || disabled ? ''
      : !validVersion(version) ? '请输入三段式版本号，例如 0.1.1。'
      : expected && expected !== version ? `与清单版本 v${expected} 不一致。` : ''
    return { key, label, version, expected, value, issue, disabled }
  })
  // Do not begin the first transfer while any chosen pair still needs attention.
  const uploads: ReleaseUpload[] = []
  for (const row of rows) {
    if (row.skip) continue
    const { manifest, installer } = row.files
    const field = fields.find(item => item.expected === manifest?.data.version)
    if (row.issue || row.missing || !manifest || !field?.version || field.issue) {
      return { rows, fields, uploads: [] }
    }
    uploads.push({ target: row.target, version: field.version, manifest: manifest.file, installer })
  }
  return { rows, fields, uploads }
}

export type ReleaseRow = ReturnType<typeof releasePlan>['rows'][number]
