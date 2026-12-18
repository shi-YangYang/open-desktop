import { useState } from 'react'
import { ChevronLeft, ChevronRight, Search } from 'lucide-react'
import { Button } from '../ui'
import { permissions, type Rights } from '../model'

export function describe(rights: Rights) {
  if (!rights.enabled) return '已停用'
  const extras = (['clipboard', 'files', 'sound'] as const)
    .filter(key => rights[key]).map(key => permissions[key])
  return [rights.control ? '键鼠控制' : '仅查看', ...extras,
    ...(rights.unattended ? ['可授权无人值守'] : [])].join(' · ')
}

const perPage = 20
export function usePage<T>(records: T[], matches: (record: T, query: string) => boolean, label: string) {
  const [input, setInput] = useState('')
  const [index, setIndex] = useState(0)
  const query = input.trim().toLowerCase()
  const rows = query ? records.filter(record => matches(record, query)) : records
  const count = Math.max(1, Math.ceil(rows.length / perPage))
  const page = Math.min(count - 1, index)
  return {
    input,
    rows: rows.slice(page * perPage, page * perPage + perPage),
    search: (
      <div className="finder">
        <Search size={16} aria-hidden />
        <input type="search" value={input} placeholder={label} aria-label={label} maxLength={80}
          onChange={e => { setInput(e.target.value); setIndex(0) }} />
      </div>
    ),
    nav: count > 1 && (
      <div className="record-pages">
        <Button variant="ghost" disabled={!page} aria-label="上一页" onClick={() => setIndex(page - 1)}>
          <ChevronLeft size={16} aria-hidden />
        </Button>
        <small>{page + 1} / {count} 页 · {rows.length} 条</small>
        <Button variant="ghost" disabled={page + 1 >= count} aria-label="下一页" onClick={() => setIndex(page + 1)}>
          <ChevronRight size={16} aria-hidden />
        </Button>
      </div>
    ),
  }
}
