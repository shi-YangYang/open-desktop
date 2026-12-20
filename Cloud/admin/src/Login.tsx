import { useState } from 'react'
import { ArrowRight, Clock3, Eye, EyeOff, LockKeyhole, ShieldCheck } from 'lucide-react'
import { Button, invalidMessage, Message } from '@ui'
import { Brand } from './ui/Brand'

interface LoginProps {
  busy: boolean
  error: string
  clearError: () => void
  login: (key: string) => void
}

export function Login({ busy, error, clearError, login }: LoginProps) {
  const [visible, setVisible] = useState(false)
  const [key, setKey] = useState('')
  const EyeIcon = visible ? EyeOff : Eye
  return (
    <main className="access-page">
      <div className="access-scene"><Brand /></div>
      <form className="access-form login-form" onSubmit={event => {
        event.preventDefault()
        if (key.trim() && !busy) login(key.trim())
      }}>
        <div className="access-icon"><ShieldCheck size={29} aria-hidden /></div>
        <h1>管理员登录</h1>
        <p id="key-hint">使用管理密钥进入后台，中转密钥不能用于登录。</p>
        <label htmlFor="key">管理密钥</label>
        <div className="password">
          <LockKeyhole aria-hidden size={18} />
          <input
            id="key"
            type={visible ? 'text' : 'password'}
            placeholder="4～8 位或原有长密钥"
            minLength={4}
            onInvalid={invalidMessage('管理密钥至少需要 4 位。')}
            autoComplete="current-password"
            autoCapitalize="none"
            spellCheck={false}
            value={key}
            onChange={e => {
              setKey(e.target.value)
              clearError()
            }}
            aria-describedby="key-hint"
            maxLength={512}
            disabled={busy}
            required
          />
          <Button
            variant="ghost"
            className="icon-button"
            aria-label={visible ? '隐藏密钥' : '显示密钥'}
            onClick={() => setVisible(!visible)}
            disabled={busy}
          >
            <EyeIcon aria-hidden size={18} />
          </Button>
        </div>
        <Message type="error">{error}</Message>
        <Button type="submit" variant="primary" busy={busy} disabled={!key.trim()} id="login-button">
          {busy ? '正在登录…' : <>登录 <ArrowRight aria-hidden size={18} /></>}
        </Button>
        <small><Clock3 aria-hidden size={15} />登录后 30 分钟自动退出</small>
      </form>
    </main>
  )
}
