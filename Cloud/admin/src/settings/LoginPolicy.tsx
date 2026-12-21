import { useState, type FormEvent } from 'react'
import { Copy, ShieldCheck } from 'lucide-react'
import { Button, Confirmation, message, PolicySwitch, Status, type DialogProps } from '@ui'
import type { DingTalk, LoginChange } from '../model'

function callbackFor(value: string) {
  if (!/^https:\/\/[^/?#@\\\s]+$/.test(value)) return ''
  try {
    const url = new URL(value)
    return url.port === '0' || value.endsWith(':') ? '' : value + '/v1/auth/dingtalk/callback'
  } catch {
    return ''
  }
}

async function copyCallback(url: string) {
  try {
    await navigator.clipboard.writeText(url)
    message.success('回调地址已复制')
  } catch {
    message.info('请选中回调地址手动复制。')
  }
}

export function LoginPolicy({ data, review }: { data: DingTalk; review: (action: LoginChange) => void }) {
  const initialUrl = data.publicUrl || (location.protocol === 'https:' ? location.origin : '')
  const [enabled, setEnabled] = useState(data.enabled)
  const [company, setCompany] = useState(data.corpId)
  const [client, setClient] = useState(data.clientId)
  const [secret, setSecret] = useState('')
  const [url, setUrl] = useState(initialUrl)
  const corpId = company.trim()
  const clientId = client.trim()
  const clientSecret = secret.trim()
  const publicUrl = url.trim().replace(/\/$/, '')
  const callback = callbackFor(publicUrl)
  const keepSecret = data.hasClientSecret && clientId === data.clientId
  const disabling = data.enabled && !enabled
  const dirty = enabled !== data.enabled || corpId !== data.corpId || clientId !== data.clientId
    || !!clientSecret || publicUrl !== initialUrl || (enabled && publicUrl !== data.publicUrl)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!dirty) return
    const change = { kind: 'dingtalk' as const, enabled, revision: data.revision }
    if (disabling) return review({ ...change, corpId: data.corpId })

    function invalid(id: string, text: string) {
      document.getElementById(id)?.focus()
      message.warning(text)
    }
    if (!/^[a-zA-Z0-9_-]{4,128}$/.test(corpId)) return invalid('corpId', '请填写正确的企业 ID（CorpId）')
    if (!/^[a-zA-Z0-9._-]{1,256}$/.test(clientId)) return invalid('clientId', '请填写正确的 Client ID')
    if (!keepSecret && !clientSecret) return invalid('clientSecret', '请填写此应用的 Client Secret')
    if (clientSecret && !/^[!-~]+$/.test(clientSecret)) return invalid('clientSecret', '请检查 Client Secret 是否包含空格或其他无效字符')
    if (!callback) return invalid('publicUrl', '请输入 HTTPS 访问地址，不含路径、账号或参数')
    review({ ...change, corpId, clientId, publicUrl, clientSecret: clientSecret || undefined })
  }

  return (
    <section className="card policy" aria-labelledby="policy-title">
      <div className="section-head">
        <div className="policy-title">
          <ShieldCheck size={21} aria-hidden />
          <h2 id="policy-title">钉钉登录</h2>
          <Status tone={dirty ? 'warning' : data.enabled ? 'success' : 'neutral'}>
            {dirty ? '待保存' : data.enabled ? '已启用' : '未启用'}
          </Status>
        </div>
        <small>有效登录 {data.online} · 近 10 分钟活跃 {data.recent}</small>
      </div>
      <form noValidate onSubmit={submit} autoComplete="off">
        <PolicySwitch label="启用钉钉登录" description={disabling ? '关闭后保留已保存的应用配置。' : '启用后，主控端和被控端启动时均需登录。'}
          checked={enabled} onChange={setEnabled} />
        {!disabling && <>
          <div className="policy-fields">
            <label className="policy-field">
              <strong>企业 ID（CorpId）</strong>
              <input id="corpId" required maxLength={128} spellCheck={false} autoCapitalize="none"
                placeholder="输入钉钉企业 ID" value={company} onChange={event => setCompany(event.target.value)} />
            </label>
            <label className="policy-field">
              <strong>应用 ID（Client ID）</strong>
              <input id="clientId" required maxLength={256} spellCheck={false} autoCapitalize="none"
                placeholder="输入应用的 Client ID" value={client} onChange={event => setClient(event.target.value)} />
            </label>
            <label className="policy-field">
              <strong>应用密钥（Client Secret）</strong>
              <input id="clientSecret" type="password" required={!keepSecret} maxLength={512} autoComplete="new-password"
                placeholder={keepSecret ? '已保存，留空保持不变' : '输入应用的 Client Secret'}
                value={secret} onChange={event => setSecret(event.target.value)} />
            </label>
            <label className="policy-field">
              <strong>HTTPS 访问地址</strong>
              <input id="publicUrl" type="url" required maxLength={512} spellCheck={false} autoCapitalize="none"
                placeholder="https://中转服务器地址" value={url} onChange={event => setUrl(event.target.value)} />
            </label>
          </div>
          <div className="policy-callback">
            <div>
              <strong>钉钉登录回调地址</strong>
              {callback ? <code>{callback}</code> : <small>填写与客户端一致的 HTTPS 中转地址后自动生成。</small>}
            </div>
            {callback && <Button type="button" aria-label="复制回调地址" onClick={() => copyCallback(callback)}>
              <Copy size={15} aria-hidden />复制
            </Button>}
          </div>
        </>}
        <div className="policy-actions">
          <small>{enabled ? '每 5 分钟续期，成功后有效期延至 24 小时。' : disabling ? '关闭后客户端无需企业登录。' : '可先保存应用配置，稍后启用。'}</small>
          <Button type="submit" variant="primary" disabled={!dirty}>保存设置</Button>
        </div>
      </form>
    </section>
  )
}

export function ConfirmLogin({ action, busy, warning, close, error, proceed, changed, active }: DialogProps & {
  action: LoginChange
  changed: boolean
  active: boolean
  proceed: () => void
}) {
  const title = !action.enabled ? '关闭钉钉登录？' : active ? '更新钉钉登录设置？' : '启用钉钉登录？'
  return (
    <Confirmation warning={warning} title={title}
      busy={busy} close={close} proceed={proceed} danger={!action.enabled} disabled={changed}
      error={changed ? '登录设置已变化，请核对新设置。' : error}
      confirm="确认保存" cancel={changed ? '查看最新设置' : '取消'}>
      <p className="dialog-text">
        {action.enabled ? `仅企业 ${action.corpId} 的成员可登录。` : '客户端将不再验证企业身份。'}
        保存后，现有连接和配对链接都会失效。
      </p>
    </Confirmation>
  )
}
