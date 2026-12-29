// Only display data belongs here. The native clients still resolve the
// selected binding and verify its current permissions before joining.
export type DeviceNote = {
  alias?: string
  group?: string
  favorite?: boolean
  lastConnected?: number
}

export type DeviceEdit = Required<Pick<DeviceNote, 'alias' | 'group' | 'favorite'>>
export const aliasLimit = 24
export const groupLimit = 12

export function deviceGroups(rows: DeviceNote[]) {
  return [...new Set(rows.flatMap(row => row.group ? [row.group] : []))].sort((a, b) => a.localeCompare(b))
}

export function inCollection(row: DeviceNote, collection: string) {
  if (collection === 'favorite') return !!row.favorite
  if (collection === 'recent') return !!row.lastConnected
  return !collection.startsWith('group:') || (row.group ?? '') === collection.slice(6)
}

const normalize = (s: string) => s.normalize('NFKC').toLowerCase().trim()

export function deviceSearch(query: string) {
  const text = normalize(query)
  const code = text.replace(/[\s-]/g, '')
  return (name: string, row?: DeviceNote & { id: string }, number?: string) =>
    !text || [name, row?.alias, row?.group, row?.id].some(value => value && normalize(value).includes(text)) ||
    !!(code && number?.includes(code))
}

type Sortable = DeviceNote & { connected?: boolean; sharing?: boolean }

export function deviceOrder<T extends Sortable>(online: (row: T) => boolean, recent: boolean) {
  const rank = (row: T) => row.connected ? 3 : row.sharing && online(row) ? 2 : online(row) ? 1 : 0
  return (a: T, b: T) => {
    const last = (b.lastConnected ?? 0) - (a.lastConnected ?? 0)
    return recent ? last : rank(b) - rank(a) || Number(!!b.favorite) - Number(!!a.favorite) || last
  }
}

export function lastConnection(seconds: number) {
  const when = new Date(seconds * 1000)
  const today = new Date()
  const time = [when.getHours(), when.getMinutes()].map(n => String(n).padStart(2, '0')).join(':')
  const date = when.toDateString() === today.toDateString() ? '今天' : `${when.getMonth() + 1}/${when.getDate()}`
  return `${date} ${time} 连接`
}
