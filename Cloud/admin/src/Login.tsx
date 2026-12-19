import { useState } from 'react'
import { ArrowRight, Eye, EyeOff, LockKeyhole, ShieldCheck } from 'lucide-react'
import { Button, Message } from '@ui'
import { Brand } from './ui/Brand'
import { RelayArt } from './ui/RelayArt'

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
    <main className="entry">
      <div className="login-panel">
        <section className="login-art">
          <Brand />
          <RelayArt />
        </section>
        <form className="login-form" onSubmit={event => {
          event.preventDefault()
          if (key.trim() && !busy) login(key.trim())
        }}>
          <h1>管理员登录</h1>
          <p id="key-hint">请使用服务器的管理密钥，而非中转密钥。</p>
          <label htmlFor="key">管理密钥</label>
          <div className="password">
            <LockKeyhole aria-hidden size={18} />
            <input
              id="key"
              type={visible ? 'text' : 'password'}
              placeholder="4～8 位或原有长密钥"
              minLength={4}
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
          <small><ShieldCheck aria-hidden size={15} />登录有效期为 30 分钟</small>
        </form>
      </div>
    </main>
  )
}
