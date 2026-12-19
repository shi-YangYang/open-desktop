import { platforms, sessionLabel, type Removal } from './model'
import { Confirmation, type DialogProps } from './ui'

interface ConfirmProps extends DialogProps {
  action: Removal
  proceed: () => void
}

export function Confirm({ action, ...dialog }: ConfirmProps) {
  const ending = action.kind === 'end'
  const title = ending
    ? '结束会话 ' + sessionLabel(action.id) + '？'
    : `下架 ${platforms[action.target].name} · ${platforms[action.target].arch} · v${action.version}？`
  return (
    <Confirmation {...dialog} title={title} danger confirm={ending ? '结束会话' : '确认下架'}>
      <p className="dialog-text">
        {ending ? '连接会立即断开。再次连接需重新授权。'
          : '客户端将无法下载此版本，已安装的版本不受影响。'}
      </p>
    </Confirmation>
  )
}
