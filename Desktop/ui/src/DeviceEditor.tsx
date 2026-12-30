import { useLayoutEffect, useRef, useState } from 'react'
import { Button, Dialog, PolicySwitch } from '@ui'
import { aliasLimit, groupLimit, labelsOf, type DeviceEdit, type DeviceNote } from '../../../Shared/Directory'

export function DeviceEditor({ name, note, groups, busy, save, close, forget, saved, disconnect }: {
  name: string; note: DeviceNote; groups: string[]; busy: boolean; saved: boolean
  save: (edit: DeviceEdit) => void; close: () => void; forget?: () => void; disconnect?: () => void
}) {
  // A poll while typing must not turn another device's change into our edit.
  const [before] = useState(() => labelsOf(note))
  const [alias, setAlias] = useState(before.alias)
  const [group, setGroup] = useState(before.group)
  const [favorite, setFavorite] = useState(before.favorite)
  const input = useRef<HTMLInputElement>(null)
  useLayoutEffect(() => { input.current?.select() }, [])
  const changed = alias.trim() !== before.alias || group.trim() !== before.group || favorite !== before.favorite
  return <Dialog title="设备设置" close={close} busy={busy}>
    <form className="device-edit" onSubmit={e => {
      e.preventDefault()
      if (changed && !busy) save({ alias: alias.trim(), group: group.trim(), favorite, before, bookKey: note.bookKey })
    }}>
      <label>备注名<input ref={input} name="alias" placeholder={name} maxLength={aliasLimit}
        value={alias} autoComplete="off" onChange={e => setAlias(e.target.value)} /></label>
      <label>分组<input name="group" placeholder="未分组" maxLength={groupLimit}
        value={group} autoComplete="off" onChange={e => setGroup(e.target.value)} /></label>
      {!!groups.length && <div className="existing-groups">
        {groups.map(label => <button type="button" key={label} aria-pressed={group === label}
          onClick={() => setGroup(group === label ? '' : label)}>{label}</button>)}
      </div>}
      <PolicySwitch label="收藏设备" checked={favorite} disabled={busy} onChange={setFavorite} />
      {note.canImport && <button type="button" className="light" disabled={busy || changed}
        onClick={() => save({ ...before, before, bookKey: note.bookKey, importLocal: true })}>将本机旧记录导入当前钉钉账号</button>}
      {disconnect && <button className="light" type="button" disabled={busy} onClick={disconnect}
        title="取消这台电脑的临时免验证，保留设备绑定">断开连接</button>}
      <div className="dialog-actions">
        {forget && <Button type="button" variant="ghost" className="unbind" disabled={busy} onClick={forget}>解除绑定</Button>}
        {saved && <Button type="button" variant="ghost" className="unbind" disabled={busy}
          onClick={() => save({ ...before, before, bookKey: note.bookKey, remove: true })}>移除记录</Button>}
        <Button type="button" disabled={busy} onClick={close}>取消</Button>
        <Button type="submit" busy={busy} disabled={!changed} variant="primary">保存</Button>
      </div>
    </form>
  </Dialog>
}
