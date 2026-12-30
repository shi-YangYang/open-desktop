import { labelsOf, type DeviceEdit, type DeviceNote } from './index'

// A share can turn into a history row (or rotate its number) mid-edit.
// Only a matching account record may keep the draft. Bound devices keep
// their separate identities for actions such as unbinding.
export function editorKey(row: DeviceNote & { id: string }) {
  if (!row.bookKey) return row.id
  if (row.id.startsWith('share:') || row.id.startsWith('note:')) return 'note:' + row.bookKey
  return row.id + ':' + row.bookKey
}

// Only fields the user actually touched are drafts. A poll from the other
// client can update the rest of the form without discarding local input.
type TextField = 'alias' | 'group'
export type NoteDraft = Partial<Record<TextField, { start: string; value: string }>> & { favorite?: boolean }

export function noteForm(row: DeviceNote, draft: NoteDraft) {
  const before = labelsOf(row)
  const alias = draft.alias?.value ?? before.alias
  const group = draft.group?.value ?? before.group
  const favorite = draft.favorite ?? before.favorite
  const edit: DeviceEdit = { alias: alias.trim(), group: group.trim(), favorite, before, bookKey: row.bookKey }
  const changed = edit.alias !== before.alias || edit.group !== before.group || favorite !== before.favorite
  const conflicts = (['alias', 'group'] as const).filter(key =>
    draft[key] && draft[key].start !== before[key] && edit[key] !== before[key])
  const latest = { ...draft }
  for (const field of conflicts) delete latest[field]
  const warning = conflicts.map(key =>
    `另一端已将${key === 'alias' ? '备注名' : '分组'}改为「${before[key] || '空'}」`).join('；')
  function text(field: TextField, value: string): NoteDraft {
    const start = draft[field]?.start ?? before[field]
    return { ...draft, [field]: value === before[field] ? undefined : { start, value } }
  }
  function star(value: boolean): NoteDraft {
    return { ...draft, favorite: value === before.favorite ? undefined : value }
  }
  return { alias, group, favorite, text, star, changed, edit, latest, warning }
}

export type DeviceGroup = { from: string; members: string[] }
export type GroupEdit = DeviceGroup & { to: string; mode: 'rename' | 'merge' | 'dissolve' }

// Always take the complete membership, not just visible search results.
// Standalone relays without an account book keep their per-device editor.
export function selectedGroup(rows: readonly DeviceNote[], collection: string): DeviceGroup | undefined {
  if (!collection.startsWith('group:')) return
  const from = collection.slice(6)
  const members = new Set<string>()
  for (const row of rows) {
    if (row.group !== from) continue
    if (!row.bookKey) return
    members.add(row.bookKey)
  }
  if (members.size) return { from, members: [...members].sort() }
}

export function groupForm(group: DeviceGroup, live: DeviceGroup | undefined, groups: string[], name: string, dissolve: boolean) {
  const to = dissolve ? '' : name.trim()
  const mode = dissolve ? 'dissolve' : groups.includes(to) && to !== group.from ? 'merge' : 'rename'
  const edit: GroupEdit = { ...group, to, mode }
  if (!live || live.from !== group.from) {
    return { edit, changed: false, action: '保存', summary: '此分组已被改名或解散。' }
  }
  if (live.members.length !== group.members.length || live.members.some((key, i) => key !== group.members[i])) {
    return { edit, review: live, changed: true, action: '刷新成员', summary: `组内设备已变更，当前共 ${live.members.length} 台。请刷新后再保存。` }
  }
  const action = dissolve ? '确认解散' : mode === 'merge' ? '合并分组' : '保存'
  const count = group.members.length
  const summary = dissolve ? `将保留全部 ${count} 台设备、备注、收藏和连接记录。` :
    mode === 'merge' ? `将「${group.from}」的 ${count} 台设备合并到「${to}」。` :
    `「${group.from}」· 共 ${count} 台设备`
  return { edit, action, summary, changed: dissolve || (!!to && to !== group.from) }
}
