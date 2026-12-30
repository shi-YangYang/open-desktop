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
const byName = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' }).compare

export function deviceGroups(rows: DeviceNote[]) {
  return [...new Set(rows.flatMap(row => row.group ? [row.group] : []))].sort(byName)
}

export function groupFilters(rows: DeviceNote[], filter: string) {
  const groups = deviceGroups(rows)
  const ungrouped = groups.length > 0 && rows.some(row => !row.group)
  const missing = filter.startsWith('group:') && !groups.includes(filter.slice(6))
  const collection = missing || (filter === 'ungrouped' && !ungrouped) ? '' : filter
  return { groups, ungrouped, collection }
}

export function inCollection(row: DeviceNote, collection: string) {
  if (collection === 'favorite') return !!row.favorite
  if (collection === 'recent') return !!row.lastConnected
  if (collection === 'ungrouped') return !row.group
  return !collection.startsWith('group:') || (row.group ?? '') === collection.slice(6)
}

const normalize = (s: string) => s.normalize('NFKC').toLowerCase().trim()

type TabTitle = { title: string; group?: string; suffix?: string }

function distinctGroup(group: string | undefined, others: { group?: string }[]) {
  const key = normalize(group ?? '')
  return key && !others.some(other => normalize(other.group ?? '') === key)
}

// Match the disambiguation used by the computer picker. Put the hint first
// so a long title can be truncated without hiding which computer it is.
export function sessionLabels(tabs: readonly TabTitle[]) {
  const names = tabs.map(tab => normalize(tab.title))
  const labels = tabs.map(({title, group, suffix}, i) => {
    const peers = tabs.filter((_, j) => i !== j && names[i] === names[j])
    if (!peers.length) return title
    const uniqueGroup = distinctGroup(group, peers)
    const uniqueCode = suffix && /^\d{4}$/.test(suffix) && !peers.some(tab => tab.suffix === suffix)
    return `${uniqueGroup ? group : uniqueCode ? suffix : i + 1} · ${title}`
  })
  // A group can itself be a code suffix or a tab number. Check the final
  // labels, not just the individual hints, before showing the switcher.
  if (new Set(labels.map(normalize)).size === labels.length) return labels
  return tabs.map(({title}, i) => `${i + 1} · ${title}`)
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

// Only current, eligible directory rows can resolve a code. Never guess
// which local tab to show from its name, suffix or a previous day's code.
export function deviceForCode<T extends { number?: string }>(
  rows: readonly T[], number: string, eligible: (row: T) => boolean,
) {
  if (!/^[1-9][0-9]{8}$/.test(number)) return
  let match: T | undefined
  for (const row of rows) {
    if (row.number !== number || !eligible(row)) continue
    if (match) return
    match = row
  }
  return match
}

export function deviceSearch(query: string) {
  // Keep a pasted 3-3-3 code together even when preceded by a name or group.
  // Otherwise "Mac 123 456 789" also finds Mac 789 456 123.
  const text = normalize(query).replace(/(^|\s)(\d{3})[\s–—-]+(\d{3})[\s–—-]+(\d{3})(?=\s|$)/g, '$1$2$3$4')
  const words = text.split(/\s+/).map(deviceCode)
  const digits = /^[\d\s–—-]+$/.test(text) ? text.replace(/\D/g, '') : ''
  return (name: string, row?: DeviceNote & { id: string }, number?: string) => {
    if (!text) return true
    if (digits && number?.includes(digits)) return true
    // A search such as "工作 Mac 123" can span a group, name and code.
    // Don't match hidden account record keys or a random numeric UUID fragment.
    const fields = [name, row?.alias, row?.group].map(value => normalize(value ?? ''))
    if (number && !digits) fields.push(number)
    if (!digits && row && !row.id.includes(':') && text.length >= 8 && normalize(row.id).startsWith(text)) return true
    return words.every(word => fields.some(field => field.includes(word)))
  }
}

type Sortable = DeviceNote & { id: string; connected?: boolean; sharing?: boolean }

export function deviceOrder<T extends Sortable>(online: (row: T) => boolean, recent: boolean, title: (row: T) => string) {
  const rank = (row: T) => row.connected ? 3 : row.sharing && online(row) ? 2 : online(row) ? 1 : 0
  return (a: T, b: T) => {
    const last = (b.lastConnected ?? 0) - (a.lastConnected ?? 0)
    const priority = recent ? last : rank(b) - rank(a) || Number(!!b.favorite) - Number(!!a.favorite) || last
    return priority || byName(title(a), title(b)) || byName(a.group ?? '', b.group ?? '') ||
      (a.bookKey || a.id).localeCompare(b.bookKey || b.id)
  }
}

// Both clients pass only their own currently actionable rows. A book entry
// never supplies a connection address or permission.
export function quickComputers<T extends Sortable & { number?: string; name?: string; host?: string }>(
  rows: readonly T[], eligible: (row: T) => boolean, title: (row: T) => string,
) {
  const seen = new Set<string>()
  const rank = deviceOrder<T>(() => true, false, title)
  const ordered = rows.filter(eligible).sort(rank).filter(row => {
    const key = row.bookKey || row.id
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
  const names = ordered.map(row => normalize(title(row)))
  const items = ordered.slice(0, 3).map((row, i) => {
    const others = ordered.filter((_, j) => i !== j && names[i] === names[j])
    let detail = row.group || (row.lastConnected ? lastConnection(row.lastConnected) : '')
    if (others.length && !distinctGroup(row.group, others)) {
      if (row.number) {
        const suffix = row.number.slice(-4)
        detail = others.some(d => d.number?.endsWith(suffix)) ? displayCode(row.number) : '尾号 ' + suffix
      } else if (row.alias) {
        detail = row.name || row.host || detail
      } else if (row.lastConnected) detail = lastConnection(row.lastConnected)
    }
    return { row, name: title(row), detail, ambiguous: others.length > 0 }
  })
  const labels = items.map(item => normalize(item.name) + '\n' + normalize(item.detail))
  labels.forEach((label, i) => {
    if (labels.indexOf(label) === labels.lastIndexOf(label)) return
    const item = items[i]!
    // A shortcut's position changes after a connection or favorite edit.
    // Keep identical names numbered independently of that order.
    const key = item.row.bookKey || item.row.id
    const before = ordered.filter((row, j) => names[j] === names[i] && (row.bookKey || row.id) < key)
    item.detail = item.row.number ? displayCode(item.row.number) : `第 ${before.length + 1} 台`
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
