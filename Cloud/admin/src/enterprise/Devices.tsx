import { useState } from 'react'
import { ShieldCheck, Unlink } from 'lucide-react'
import { permissions, when, type AccessChange, type Directory, type Rights } from '../model'
import { Button, Dialog, Message, Status, type DialogProps } from '../ui'
import { sessionLabel } from '../Sessions'
import { describe, usePage } from './Records'

interface DeviceProps {
  directory: Directory
  review: (change: AccessChange) => void
  stale: boolean
}

function Endpoint({ name, online }: { name: string; online: boolean }) {
  return (
    <div className="endpoint">
      <strong>{name}</strong>
      <Status tone={online ? 'success' : 'neutral'}>{online ? '在线' : '离线'}</Status>
    </div>
  )
}

export function Devices({ directory, review, stale }: DeviceProps) {
  const { boundOnly, revision, devices } = directory
  const page = usePage(devices, (d, q) => [d.host, d.viewer, d.id].some(s => s.toLowerCase().includes(q)), '搜索设备名称或绑定编号')
  return (
    <>
      <section className="card section-head access-summary">
        <div>
          <h2><ShieldCheck size={19} aria-hidden />{boundOnly ? '仅限已绑定设备' : '允许一次性邀请'}</h2>
          <small>{boundOnly ? '新设备配对前需要先恢复一次性邀请。' : '设备权限仅限制已绑定连接。如需强制执行，请限制接入范围。'}</small>
        </div>
        <Button disabled={stale} onClick={() => review({ kind: 'access', revision, boundOnly: !boundOnly })}>
          {boundOnly ? '允许一次性邀请' : '仅允许已绑定设备'}
        </Button>
      </section>
      <section className="card device-records">
        <div className="section-head"><h2>设备绑定 · {devices.length}</h2>{page.search}</div>
        {!page.rows.length && (
          <div className="empty"><span><Unlink size={22} aria-hidden /></span>
            <strong>{page.input ? '没有匹配的设备' : '暂无设备绑定'}</strong>
            {!page.input && <small>共享时双方都选择绑定，才会在这里显示。</small>}
          </div>
        )}
        {page.rows.map(d => (
          <article key={d.id} className="device-row">
            <div><small>被控端</small><Endpoint name={d.host} online={d.hostOnline} /></div>
            <div><small>主控端</small><Endpoint name={d.viewer} online={d.viewerOnline} /></div>
            <div>
              <small title={d.id}>{sessionLabel(d.id)} · {when(d.created)} 绑定</small>
              <p>{describe(d.rights)}</p>
            </div>
            <div className="device-actions">
              <Button disabled={stale} onClick={() => review({ kind: 'policy', device: d })}>编辑权限</Button>
              <Button variant="remove" disabled={stale} onClick={() => review({ kind: 'revoke', device: d })}>解除</Button>
            </div>
          </article>
        ))}
        {page.nav}
      </section>
    </>
  )
}

interface ReviewProps extends DialogProps {
  directory?: Directory
  stale: boolean
  action: AccessChange
  proceed: (change: AccessChange) => void
}

export function AccessDialog({ action, directory, stale, busy, error, warning, close, proceed }: ReviewProps) {
  const [rights, setRights] = useState<Rights | undefined>(action.kind === 'policy' ? action.device.rights : undefined)
  const changed = action.kind === 'access'
    ? directory?.revision !== action.revision
    : directory?.devices.find(d => d.id === action.device.id)?.revision !== action.device.revision
  const title = action.kind === 'access' ? (action.boundOnly ? '仅允许已绑定设备？' : '恢复一次性邀请？')
    : action.kind === 'revoke' ? '解除设备绑定？' : '编辑设备权限'
  const unchanged = action.kind === 'policy' && (Object.keys(permissions) as (keyof Rights)[])
    .every(key => rights?.[key] === action.device.rights[key])
  const save = () => proceed(action.kind === 'policy' && rights
    ? { kind: 'policy', device: { ...action.device, rights } } : action)
  return (
    <Dialog title={title} busy={busy} close={close} warning={warning}>
      {action.kind === 'access' ? (
        <p className="dialog-text">{action.boundOnly
          ? '所有一次性邀请和通过邀请建立的连接将立即失效。新设备将无法配对。'
          : '持有共享密钥的用户可以发起新邀请。一次性会话不受已绑定设备权限的限制。'}</p>
      ) : (
        <>
          <p className="dialog-text">{action.device.viewer} → {action.device.host} · {sessionLabel(action.device.id)}</p>
          {rights && (
            <div className="rights-grid">
              {(Object.keys(permissions) as (keyof Rights)[]).map(key => (
                <label className="policy-row" key={key}>
                  {permissions[key]}
                  <input type="checkbox" role="switch" className="policy-switch" checked={rights[key]}
                    disabled={busy || (key !== 'enabled' && !rights.enabled)}
                    onChange={e => setRights({ ...rights, [key]: e.target.checked })} />
                </label>
              ))}
              <small>允许不等于自动开启。剪贴板、文件、声音和无人值守仍需本机授权。</small>
            </div>
          )}
          <Message type="warning">{action.kind === 'revoke'
            ? '连接将立即断开并撤销授权。再次连接需要双方重新配对。'
            : '保存后会断开此绑定的连接，并清除待处理的请求和无人值守授权。'}</Message>
        </>
      )}
      <Message type="error">{changed ? '权限已经变化，请关闭并重新打开。' : stale ? '同步失败，请先刷新。' : error}</Message>
      <div className="dialog-actions">
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant={action.kind === 'revoke' ? 'danger' : 'primary'} busy={busy}
          disabled={stale || changed || unchanged} onClick={save}>
          {action.kind === 'revoke' ? '确认解除' : '确认保存'}
        </Button>
      </div>
    </Dialog>
  )
}
