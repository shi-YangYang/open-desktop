import type { Find } from '../dom'

// Filter the existing list locally. A refresh invalidates the old options;
// a click that was already in progress must never choose a replacement.
export class SourcePicker {
  readonly panel: HTMLDialogElement
  readonly button: HTMLButtonElement

  constructor(find: Find, options: HTMLSelectElement, release: () => void, choose: (value: string) => void) {
    this.panel = find<HTMLDialogElement>('.source-picker')
    this.button = find<HTMLButtonElement>('.find-source')
    const panel = this.panel,
      query = panel.querySelector('input')!,
      kind = panel.querySelector('select')!
    const list = panel.querySelector('.source-list')!,
      summary = panel.querySelector('small')!
    const filter = () => {
      const term = query.value.trim().toLocaleLowerCase()
      const rows = []
      for (const option of options.options) {
        const type = option.value === '$main-display' || option.value.startsWith('$display-') ? 'display' : 'window'
        const label = option.textContent || ''
        if ((kind.value && type !== kind.value) || !label.toLocaleLowerCase().includes(term)) continue
        const row = document.createElement('button')
        row.textContent = (type === 'display' ? '显示器' : '窗口') + ' · ' + label
        if (option.selected) {
          row.setAttribute('aria-current', 'true')
          row.textContent = '当前 · ' + row.textContent
        }
        row.onclick = () => {
          if (!panel.open || !list.contains(row) || options.disabled || option.parentElement !== options) return
          panel.close()
          options.value = option.value
          choose(option.value)
        }
        rows.push(row)
      }
      list.replaceChildren(...rows)
      list.scrollTop = 0
      summary.textContent = rows.length ? '找到 ' + rows.length + ' 项，点击切换' : '没有匹配的画面'
    }
    panel.querySelector('button')!.onclick = () => panel.close()
    panel.onclose = () => {
      if (!panel.open) {
        query.value = kind.value = ''
        list.replaceChildren()
      }
    }
    query.oninput = kind.onchange = filter
    this.button.onclick = () => {
      if (options.disabled) return
      release()
      query.value = kind.value = ''
      filter()
      panel.showModal()
    }
  }
}
