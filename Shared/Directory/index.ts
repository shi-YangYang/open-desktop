// Only display data belongs here. The native clients still resolve the
// selected binding and verify its current permissions before joining.
export type DeviceNote = {
  bookKey?: string
  canImport?: boolean
  alias?: string
  group?: string
  favorite?: boolean
  lastConnected?: number
}

export function labelsOf(row: DeviceNote) {
  return { alias: row.alias ?? '', group: row.group ?? '', favorite: !!row.favorite }
}

type Labels = ReturnType<typeof labelsOf>
export type DeviceEdit = Labels & { bookKey?: string; before: Labels; remove?: boolean; importLocal?: boolean }

export function favoriteEdit(row: DeviceNote): DeviceEdit {
  const before = labelsOf(row)
  return { ...before, before, bookKey: row.bookKey, favorite: !before.favorite }
}
export const aliasLimit = 24
export const groupLimit = 12

export function deviceGroups(rows: DeviceNote[]) {
  return [...new Set(rows.flatMap(row => row.group ? [row.group] : []))].sort((a, b) => a.localeCompare(b, 'zh-CN'))
}

export function inCollection(row: DeviceNote, collection: string) {
  if (collection === 'favorite') return !!row.favorite
  if (collection === 'recent') return !!row.lastConnected
  return !collection.startsWith('group:') || (row.group ?? '') === collection.slice(6)
}

const normalize = (s: string) => s.normalize('NFKC').toLowerCase().trim()

// Repeated defaults such as "Mac" should not produce indistinguishable tabs.
// Use their visible position, never a device identifier or a stored rename.
export function sessionLabels(titles: string[]) {
  const names = titles.map(normalize)
  return titles.map((title, i) => names.indexOf(names[i]!) === names.lastIndexOf(names[i]!) ? title : `${i + 1} · ${title}`)
}

// Accept grouped codes from the clipboard. Never extract a number from a
// link or from a text containing both the code and a password.
export function deviceCode(value: string) {
  return value.replace(/[０-９]/g, c => String(c.charCodeAt(0) - 0xff10))
    .replace(/\s/g, '').replace(/^(\d{3})[-－–—](\d{3})[-－–—](\d{3})$/, '$1$2$3')
}

export function displayCode(number: string) {
  return number.replace(/^(\d{3})(\d{3})(\d{3})$/, '$1 $2 $3')
}

export function deviceSearch(query: string) {
  const text = normalize(query)
  const words = text.split(/\s+/).map(deviceCode)
  const digits = /^[\d\s–—-]+$/.test(text) ? text.replace(/\D/g, '') : ''
  return (name: string, row?: DeviceNote & { id: string }, number?: string) => {
    if (!text) return true
    if (digits && number?.includes(digits)) return true
    // A search such as "工作 Mac 123" can span a group, name and code.
    // Don't match hidden account record keys or a random numeric UUID fragment.
    const fields = [name, row?.alias, row?.group].map(value => normalize(value ?? ''))
    if (number && !digits) fields.push(number)
    if (!digits && row && !row.id.includes(':') && text.length >= 8) fields.push(normalize(row.id))
    return words.every(word => fields.some(field => field.includes(word)))
  }
}

type Sortable = DeviceNote & { connected?: boolean; sharing?: boolean }

export function deviceOrder<T extends Sortable>(online: (row: T) => boolean, recent: boolean) {
  const rank = (row: T) => row.connected ? 3 : row.sharing && online(row) ? 2 : online(row) ? 1 : 0
  return (a: T, b: T) => {
    const last = (b.lastConnected ?? 0) - (a.lastConnected ?? 0)
    return recent ? last : rank(b) - rank(a) || Number(!!b.favorite) - Number(!!a.favorite) || last
  }
}

// Both clients pass only their own currently actionable rows. A book entry
// never supplies a connection address or permission.
export function quickComputers<T extends Sortable & { id: string; number?: string }>(
  rows: readonly T[], eligible: (row: T) => boolean, title: (row: T) => string,
) {
  const seen = new Set<string>()
  const rank = deviceOrder<T>(() => true, false)
  const ordered = rows.filter(eligible).sort((a, b) => rank(a, b) ||
    normalize(title(a)).localeCompare(normalize(title(b)), 'zh-CN') || (a.bookKey || a.id).localeCompare(b.bookKey || b.id)
  ).filter(row => {
    const key = row.bookKey || row.id
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
  const names = ordered.map(row => normalize(title(row)))
  const items = ordered.slice(0, 3).map((row, i) => {
    const others = ordered.filter((_, j) => i !== j && names[i] === names[j])
    let detail = row.group || (row.lastConnected ? lastConnection(row.lastConnected) : '')
    if (others.length && row.number && (!row.group || others.some(d => d.group === row.group))) {
      const suffix = row.number.slice(-4)
      detail = others.some(d => d.number?.endsWith(suffix)) ? displayCode(row.number) : '尾号 ' + suffix
    }
    return { row, name: title(row), detail, ambiguous: others.length > 0 }
  })
  return { items, total: ordered.length }
}

export function lastConnection(seconds: number) {
  const when = new Date(seconds * 1000)
  const today = new Date()
  const time = [when.getHours(), when.getMinutes()].map(n => String(n).padStart(2, '0')).join(':')
  const date = when.toDateString() === today.toDateString() ? '今天' : `${when.getMonth() + 1}/${when.getDate()}`
  return `${date} ${time} 连接`
}
