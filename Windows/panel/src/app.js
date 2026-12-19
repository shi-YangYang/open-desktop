import { renderAccount, shareError, showStartup } from './Account'
import { $ } from './dom'
import { setupSharing } from './sharing'
import { setupDevices } from './devices'
import { setupViewers } from './viewer/tabs'

if (window.chrome?.webview) {
  $('chrome').hidden = false
  const send = command => window.chrome.webview.postMessage(command)
  for (const command of ['minimize', 'zoom', 'close']) $(command).onclick = () => send(command)
  $('drag').onmousedown = event => {
    if (event.button !== 0) return
    event.preventDefault()
    send(event.detail === 2 ? 'zoom' : 'drag')
  }
}

let account, snapshot, pending
let busy = false, offline = false, downloading = false
const ready = () => account?.phase === 'ready'
const canOpen = () => ready() && !snapshot?.active && !snapshot?.installed && !downloading
const sharing = setupSharing(statusNow, shareError)
const viewers = setupViewers({ canOpen, selectPage, statusNow })
const devices = setupDevices({ openRemote: viewers.openRemote, selectPage, statusNow })

const pages = { share: 'sharing', control: 'control', device: 'device', settings: 'settings' }
function selectPage(page) {
  for (const [key, section] of Object.entries(pages)) {
    $(section).hidden = key !== page
    const tab = $(key + '-tab')
    if (key === page) tab.setAttribute('aria-current', 'page')
    else tab.removeAttribute('aria-current')
  }
  viewers.show(page === 'control')
}
for (const page of ['share', 'control', 'settings']) $(page + '-tab').onclick = () => selectPage(page)

function showBadge(enabled) {
  const tab = $('settings-tab')
  tab.toggleAttribute('data-update', enabled)
  if (enabled) tab.setAttribute('aria-label', '设置，有新版本')
  else tab.removeAttribute('aria-label')
}

function setDownloading(value) {
  downloading = value
  render()
}

function render() {
  document.body.toggleAttribute('data-offline', offline)
  if (!account) return showStartup(offline)
  const { viewers = 0, active = false, installed = '', download = null } = snapshot || {}
  renderAccount({ account, action, busy, offline, active, installed, viewers, download,
    downloading, setDownloading, showBadge, refresh: statusNow })
  if (!ready()) return

  // A status refresh must not undo the current download or viewer restrictions.
  $('control-tab').disabled = !canOpen()
  $('device-tab').disabled = !!installed || downloading
  $('share-tab').toggleAttribute('data-live',active)
  $('share-tab').querySelector('span').textContent = active ? '共享中' : '共享本机'
  $('share-tab').disabled = viewers > 0 || downloading
  $('settings-tab').disabled = active || !!installed
  devices.status({ active, installed, viewers, downloading })
  $('desktop').toggleAttribute('data-retrying', account.retrying)
  $('identity').textContent = account.retrying ? '正在重试' : account.authenticated ? '钉钉已登录' : '已连接服务'
  $('server-host').textContent = account.server.slice(8)
}

function access(next) {
  const changed = account?.phase !== next.phase
  account = next
  if (!changed) return
  const active = ready()
  $('gate').hidden = active
  $('desktop').hidden = !active
  window.encoderAvailable(active)
  devices.available(active)
  if (active) {
    $('address').value = next.server
    selectPage('share')
  } else {
    snapshot = null
    downloading = false
    viewers.close()
    sharing.clear()
  }
}

function unavailable() {
  offline = true
  sharing.clearInvite()
  $('state').removeAttribute('data-live')
  $('state').textContent = '无法确认共享状态'
  render()
}

async function action(op, value = '') {
  if (busy) return
  pending?.abort()
  busy = true
  render()
  try {
    const response = await fetch('account', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ op, value }),
    })
    if (!response.ok) throw new Error()
    access(await response.json())
    offline = false
  } catch {
    unavailable()
  } finally {
    busy = false
    render()
    await statusNow()
  }
}

// Let regular ticks finish. Explicit user actions supersede an older snapshot.
async function statusNow() {
  if (busy) return
  pending?.abort()
  const request = pending = new AbortController()
  const timer = setTimeout(() => request.abort(), 5000)
  const started = Date.now()
  try {
    const response = await fetch('status', { cache: 'no-store', signal: request.signal })
    if (!response.ok) throw new Error()
    const data = await response.json()
    if (request !== pending || busy) return
    offline = false
    // An action error may be present only on the POST response, not on a status poll.
    if (ready() || account?.phase !== data.account.phase || data.account.error) access(data.account)
    if (ready()) {
      snapshot = data
      if (data.installed) downloading = false
      if (data.installed || (data.active && $('device').hidden)) selectPage('share')
      $('bind-state').textContent = data.binding
      sharing.status(data, started)
    }
    render()
  } catch {
    if (request === pending && !busy) unavailable()
  } finally {
    clearTimeout(timer)
    if (request === pending) pending = null
  }
}

async function start() {
  showStartup(false)
  try {
    const response = await fetch('account', { signal: AbortSignal.timeout(5000) })
    if (!response.ok) throw new Error()
    const initial = await response.json()
    access(initial)
    render()
    if (initial.phase === 'server' && initial.server && !initial.error) await action('connect', initial.server)
    else await statusNow()
  } catch {
    unavailable()
  }
}
start().finally(() => setInterval(() => { if (!pending) statusNow() }, 1500))
