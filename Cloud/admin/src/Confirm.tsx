import { platforms, type Removal } from './model'
import { sessionLabel } from './Sessions'
import { Button, Dialog, Message, type DialogProps } from './ui'

interface ConfirmProps extends DialogProps {
  action: Removal
  proceed: () => void
}

export function Confirm({ action, busy, warning, error, close, proceed }: ConfirmProps) {
  const ending = action.kind === 'end'
  const title = ending
    ? '结束会话 ' + sessionLabel(action.id) + '？'
    : `下架 ${platforms[action.target].name} · ${platforms[action.target].arch} · v${action.version}？`
  return (
    <Dialog warning={warning} title={title} close={close} busy={busy}>
      <p className="dialog-text">
        {ending ? '会话将立即断开并撤销授权，再次连接需重新配对。'
          : '客户端将无法再检查和下载此版本，已安装的客户端不受影响。'}
      </p>
      <Message type="error">{error}</Message>
      <div className="dialog-actions">
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant="danger" busy={busy} onClick={proceed}>{ending ? '结束会话' : '确认下架'}</Button>
      </div>
    </Dialog>
  )
}
