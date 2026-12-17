import { useState } from 'react'
import { BadgeCheck, ShieldCheck } from 'lucide-react'
import { Button, Dialog, Message, Status, type DialogProps } from '../ui'
import type { DingTalk, LoginChange } from '../model'

export function LoginPolicy({ data, review }: { data: DingTalk; review: (action: LoginChange) => void }) {
  const [enabled, setEnabled] = useState(data.enabled)
  const [value, setValue] = useState(data.corpId)
  const corpId = enabled ? value.trim() : data.corpId
  const unchanged = enabled === data.enabled && corpId === data.corpId
  const valid = !enabled || (data.configured && /^[a-zA-Z0-9_-]{4,128}$/.test(corpId))
  return (
    <section className="card policy" aria-labelledby="policy-title">
      <div className="section-head">
        <div className="policy-title">
          <ShieldCheck size={21} aria-hidden />
          <h2 id="policy-title">钉钉登录</h2>
          <Status tone={data.enabled ? 'success' : 'neutral'}>{data.enabled ? '已启用' : '未启用'}</Status>
        </div>
        <small>有效登录 {data.online} · 近 10 分钟活跃 {data.recent}</small>
      </div>
      <form onSubmit={event => {
        event.preventDefault()
        if (valid && !unchanged) review({ kind: 'dingtalk', enabled, corpId, revision: data.revision })
      }}>
        <label className="policy-row">
          <span><strong>启动时验证企业身份</strong>
            <small>共享端和控制端都需先登录，配对仍需一次性链接。</small>
          </span>
          <input type="checkbox" className="policy-switch" role="switch" aria-label="启用钉钉登录"
            checked={enabled} onChange={event => setEnabled(event.target.checked)} />
        </label>
        {enabled && (
          <label className="policy-field">
            <strong>企业 ID（CorpId）</strong>
            <input id="corpId" required maxLength={128} autoComplete="off" spellCheck={false}
              placeholder="ding…" value={value} onChange={event => setValue(event.target.value)} />
            <small>在钉钉开发者后台查看。只有该企业的成员可以登录。</small>
          </label>
        )}
        {data.configured
          ? <div className="policy-callback">
              <strong><BadgeCheck size={17} aria-hidden />应用已配置</strong>
              <small>钉钉登录回调地址</small><code>{data.callback}</code>
            </div>
          : <Message type="warning">启用前，请在中转服务配置钉钉应用的 Client ID、Client Secret 和 HTTPS 访问地址。</Message>}
        <div className="policy-actions">
          <small>每 5 分钟发送心跳。登录或续期成功后有效 24 小时，计为一次活跃。</small>
          <Button type="submit" variant="primary" disabled={!valid || unchanged}>保存设置</Button>
        </div>
      </form>
    </section>
  )
}

export function ConfirmLogin({ action, busy, warning, close, error, proceed, changed }: DialogProps & {
  action: LoginChange
  changed: boolean
  proceed: () => void
}) {
  return (
    <Dialog warning={warning} title={action.enabled ? '启用此企业的钉钉登录？' : '关闭钉钉登录？'} busy={busy} close={close}>
      <p className="dialog-text">
        {action.enabled ? `仅企业 ${action.corpId} 的成员可登录。` : '客户端将不再验证企业身份。'}
        保存后，现有连接和配对链接都会失效。
      </p>
      <Message type="error">{changed ? '登录设置已被修改，请关闭并核对最新设置。' : error}</Message>
      <div className="dialog-actions">
        <Button disabled={busy} onClick={close}>{changed ? '查看最新设置' : '取消'}</Button>
        <Button disabled={changed} variant={action.enabled ? 'primary' : 'danger'} busy={busy} onClick={proceed}>确认保存</Button>
      </div>
    </Dialog>
  )
}
