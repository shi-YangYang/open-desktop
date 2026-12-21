import { sessionLabel, type AuditEvent, type HistoryPage } from '../model'
import { Message, Status } from '@ui'
import { describe, usePage } from './Records'

const actors: Record<string, string> = {
  admin: '管理员', host: '被控端', viewer: '主控端', service: '中转服务', peers: '双方',
}

const actions: Record<string, string> = {
  login: '后台登录', 'login-denied': '后台登录失败', logout: '后台退出', end: '强制结束会话',
  'dingtalk-on': '启用或调整钉钉登录', 'dingtalk-off': '关闭钉钉登录',
  'dingtalk-config': '保存钉钉应用配置', 'bound-only': '仅允许已绑定设备',
  'invites-enabled': '允许一次性邀请', publish: '发布版本', withdraw: '下架版本', policy: '修改设备权限',
  revoke: '管理员解除绑定', invite: '创建邀请', claim: '接受邀请', stop: '主动断开',
  connected: '双方已接入', reconnected: '恢复连接', closed: '会话关闭', bind: '双方确认绑定',
  unbind: '主动解除绑定', request: '申请连接', cancel: '取消申请', accept: '同意本次连接',
  decline: '拒绝连接', automatic: '免验证码重连', verified: '验证码连接', arm: '开启心跳续期', disarm: '停止心跳续期', disconnect: '断开连接',
  control: '发送键鼠操作', clipboard: '发送剪贴板文本', 'file-offer': '发起文件传输',
  'file-verified': '接收并校验文件', sound: '发送系统声音',
}

const dateTime = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'medium', hour12: false })

function description(event: AuditEvent) {
  return [actions[event.action] ?? event.action, event.release,
    event.hours && event.hours + ' 小时', event.rights && describe(event.rights)].filter(Boolean).join(' · ')
}

export function Audit({ log }: { log: HistoryPage }) {
  const page = usePage(log.events, (e, q) =>
    [description(e), actors[e.actor], e.binding, e.room, e.tag].some(v => v?.toLowerCase().includes(q)),
  '搜索操作、角色或编号')
  return (
    <>
      {log.writeError && <Message type="error">审计记录写入磁盘失败，请检查服务存储空间和权限。</Message>}
      <section className="card audit-records">
        <div className="section-head"><h2>最近操作 · {log.events.length}</h2>{page.search}</div>
        <p className="audit-summary">仅保留最近 {log.limit} 条，不记录按键、文本、文件名或画面。</p>
        {!page.rows.length && <div className="empty"><strong>{page.input ? '没有匹配的记录' : '暂无操作记录'}</strong></div>}
        {page.rows.map(e => (
          <article className="audit-row" key={e.id}>
            <time dateTime={e.at}>{dateTime.format(new Date(e.at))}</time>
            <div>{actors[e.actor] ?? e.actor}{e.tag && <small> · {e.tag}</small>}</div>
            <div>
              <strong>{description(e)}</strong>
              <small>
                {e.binding && <span title={e.binding}>绑定 {sessionLabel(e.binding)} </span>}
                {e.room && <span title={e.room}>会话 {sessionLabel(e.room)}</span>}
              </small>
            </div>
            <Status tone={e.reported ? 'info' : 'neutral'}>{e.reported ? '客户端上报' : '服务端记录'}</Status>
          </article>
        ))}
        {page.nav}
      </section>
    </>
  )
}
