import { useLayoutEffect, useRef, useState } from 'react'
import { Button, Dialog, PolicySwitch } from '@ui'
import { aliasLimit, groupLimit, type DeviceEdit, type DeviceNote } from '../../../Shared/Directory'
import { groupForm, noteForm, type DeviceGroup, type GroupEdit, type NoteDraft } from '../../../Shared/Directory/editor'

function GroupChoices({ groups, value, disabled, select }: {
  groups: string[]; value: string; disabled: boolean; select: (next: string) => void
}) {
  if (!groups.length) return null
  return <div className="existing-groups">
    {groups.map(label => <button type="button" key={label} aria-pressed={value === label} disabled={disabled}
      onClick={() => select(value === label ? '' : label)}>{label}</button>)}
  </div>
}

export function GroupEditor({ initial, live, groups, busy, stale, save, close }: {
  initial: DeviceGroup; live?: DeviceGroup; groups: string[]; busy: boolean; stale: boolean
  save: (change: GroupEdit) => void; close: () => void
}) {
  const [group, setGroup] = useState(initial)
  const [name, setName] = useState(group.from)
  const [dissolve, setDissolve] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  useLayoutEffect(() => { if (!dissolve) input.current?.select() }, [dissolve])
  const { edit, summary, changed, action, review } = groupForm(group, live, groups, name, dissolve)
  return <Dialog title={dissolve ? `解散「${group.from}」？` : '管理分组'} close={close} busy={busy}>
    <form className="device-edit" onSubmit={e => {
      e.preventDefault()
      if (!busy && !stale && changed && !review && edit.mode === 'rename') save(edit)
    }}>
      {!dissolve && <>
        <label>分组名称<input ref={input} autoComplete="off" value={name} disabled={busy} maxLength={groupLimit}
          onChange={e => setName(e.target.value)} /></label>
        <GroupChoices groups={groups.filter(item => item !== group.from)} value={name} disabled={busy} select={setName} />
      </>}
      <p role="status">{stale ? '正在重新连接，恢复后可继续保存。' : summary}</p>
      <div className="dialog-actions">
        {!dissolve && <Button type="button" variant="ghost" className="unbind" disabled={busy}
          onClick={() => setDissolve(true)}>解散分组</Button>}
        <Button type="button" disabled={busy} onClick={() => dissolve ? setDissolve(false) : close()}>取消</Button>
        {review ? <Button type="button" variant="primary" disabled={busy || stale} onClick={() => setGroup(review)}>{action}</Button> :
          <Button type={edit.mode === 'rename' ? 'submit' : 'button'} variant={dissolve ? 'danger' : 'primary'}
            onClick={edit.mode !== 'rename' ? () => save(edit) : undefined} busy={busy} disabled={!changed || stale}>{action}</Button>}
      </div>
    </form>
  </Dialog>
}

export function DeviceEditor({ name, note, groups, busy, stale, save, close, forget, saved, disconnect }: {
  name: string; note: DeviceNote; groups: string[]; busy: boolean; stale: boolean; saved: boolean
  save: (edit: DeviceEdit) => void; close: () => void; forget?: () => void; disconnect?: () => void
}) {
  const [draft, setDraft] = useState<NoteDraft>({})
  const { alias, group, favorite, text, star, edit, changed, latest, warning } = noteForm(note, draft)
  const input = useRef<HTMLInputElement>(null)
  useLayoutEffect(() => { input.current?.select() }, [])
  const blocked = busy || (!!note.bookKey && stale)
  return <Dialog title="设备设置" close={close} busy={busy}>
    <form className="device-edit" onSubmit={e => {
      e.preventDefault()
      if (changed && !blocked && !warning) save(edit)
    }}>
      <label>备注名<input ref={input} name="alias" placeholder={name} maxLength={aliasLimit}
        value={alias} disabled={busy} autoComplete="off" onChange={e => setDraft(text('alias', e.target.value))} /></label>
      <label>分组<input name="group" placeholder="未分组" maxLength={groupLimit}
        value={group} disabled={busy} autoComplete="off" onChange={e => setDraft(text('group', e.target.value))} /></label>
      <GroupChoices groups={groups} value={group} disabled={busy} select={value => setDraft(text('group', value))} />
      <PolicySwitch label="收藏设备" checked={favorite} disabled={busy} onChange={value => setDraft(star(value))} />
      {blocked && !busy ? <p role="status">正在重新连接，恢复后可继续保存。</p> :
        warning && <p role="status">{warning} <button type="button" className="text" disabled={busy}
          onClick={() => setDraft(latest)}>使用最新值</button></p>}
      {note.canImport && <button type="button" className="light" disabled={blocked || changed}
        onClick={() => save({ ...edit, importLocal: true })}>将本机旧记录导入当前钉钉账号</button>}
      {disconnect && <button className="light" type="button" disabled={busy} onClick={disconnect}
        title="取消这台电脑的临时免验证，保留设备绑定">断开连接</button>}
      <div className="dialog-actions">
        {forget && <Button type="button" variant="ghost" className="unbind" disabled={busy} onClick={forget}>解除绑定</Button>}
        {saved && <Button type="button" variant="ghost" className="unbind" disabled={blocked}
          onClick={() => save({ ...edit, remove: true })}>移除记录</Button>}
        <Button type="button" disabled={busy} onClick={close}>取消</Button>
        <Button type={warning ? 'button' : 'submit'} onClick={warning ? () => save(edit) : undefined}
          busy={busy} disabled={!changed || blocked} variant="primary">{warning ? '保存我的修改' : '保存'}</Button>
      </div>
    </form>
  </Dialog>
}
