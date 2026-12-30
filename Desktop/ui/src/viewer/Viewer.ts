import { message } from '@ui'
import { stream } from '../native'
import { $, elements, type Find } from '../dom'
import { Transfer, type FilePacket } from '../transfer'
import { SourcePicker } from './SourcePicker'
import { TrendPanel } from './TrendPanel'

export type ViewerRequest = { link: string; bindName: string } | { number: string; password: string; bindName: string } | { device: string; code?: string }
type AuxMessage =
  | {
      type: 'hello'
      virtual: boolean
      readOnly: boolean
      suspend: boolean
      sound: boolean
      tune: boolean
      keyboard: string
      clipboard: boolean
    }
  | { type: 'audio'; data: string }
  | { type: 'sound' | 'clipState'; enabled: boolean; revoked?: boolean; error?: string }
  | { type: 'tuned' }
  | { type: 'share'; files: boolean }
  | FilePacket
type Quality = { type: 'tune'; quality: string; edge: number; fps: number; codec: string }
type QualityForm = HTMLFormElement & { elements: Record<'fps' | 'quality' | 'edge' | 'codec', HTMLSelectElement> }
type Header = { id: string; instance: string; source: string; codec: 'jpeg' | 'avc'; avcParameterSets?: string[] }
type Frame = { meta: Header; id: number; generation: number }
const frameHeader = new TextDecoder()
type Point = [number, number]
type Pointer = { id: number; x: number; y: number }

declare global {
  interface HTMLElementEventMap {
    gesturestart: MouseEvent
    gesturechange: MouseEvent & { scale: number }
    gestureend: MouseEvent
  }
}

// All host platforms publish four-byte length-prefixed NAL units. WebCodecs
// accepts Annex B without a description. Prefix SPS/PPS only for sync frames.
function annexB(bytes: Uint8Array, sets: Uint8Array[]) {
  // The WebSocket message belongs to this frame. Each length occupies
  // exactly the space of its start code, so delta frames need no copy.
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  let count = sets.length
  for (let i = 0; i < bytes.length;) {
    const n = view.getUint32(i)
    if (!n || n > bytes.length - i - 4 || ++count > 2048) throw Error()
    view.setUint32(i, 1)
    i += 4 + n
  }
  if (!sets.length) return bytes
  const data = new Uint8Array(sets.reduce((size, set) => size + 4 + set.length, bytes.length))
  let offset = 0
  for (const part of sets) {
    if (!part.length) throw Error()
    data[offset + 3] = 1
    offset += 4
    data.set(part, offset)
    offset += part.length
  }
  data.set(bytes, offset)
  return data
}

// Relative to the fitted picture. Keep the focus in source coordinates so
// a resize, a decoder resolution change or a tab switch cannot move a click.
class LocalViewport {
  static levels = [1, 1.25, 1.5, 2, 3, 4]
  level = 0
  x = 0.5
  y = 0.5
  reset() {
    this.level = 0
    this.x = this.y = 0.5
  }
  get scale() {
    return LocalViewport.levels[this.level]!
  }
  zoom(level: number, x = this.x, y = this.y) {
    const before = this.scale
    this.level = Math.max(0, Math.min(level, LocalViewport.levels.length - 1))
    this.x = x + ((this.x - x) * before) / this.scale
    this.y = y + ((this.y - y) * before) / this.scale
  }
  layout(w: number, h: number, iw: number, ih: number) {
    const k = this.scale * Math.min(w / iw, h / ih),
      width = k * iw,
      height = k * ih
    const bound = (c: number, edge: number) => (edge >= 0.5 ? 0.5 : Math.min(1 - edge, Math.max(edge, c)))
    this.x = bound(this.x, w / (2 * width))
    this.y = bound(this.y, h / (2 * height))
    return { left: w / 2 - width * this.x, top: h / 2 - height * this.y, width, height }
  }
}

export class Viewer {
  readonly root: HTMLElement
  readonly editor: HTMLDialogElement
  readonly clip: HTMLButtonElement
  private readonly done: (reason: string) => void
  private readonly find: Find
  private readonly canvas: HTMLCanvasElement
  private readonly paint: CanvasRenderingContext2D
  private readonly stage: HTMLElement
  private readonly msg: HTMLElement
  private readonly targets: HTMLSelectElement
  private readonly transport: HTMLElement
  private readonly tune: HTMLButtonElement
  private readonly quality: QualityForm
  private readonly sound: HTMLButtonElement
  private readonly picker: SourcePicker
  private readonly trend: TrendPanel
  private readonly ws: WebSocket
  onConnected?: (binding: string) => void

  online = false
  private clipboard: 'off' | 'pending' | 'on' = 'off'
  closed = false
  backgrounded = false
  private canSuspend = false
  private suspended = false
  private resuming = false
  private chooseRequired = false
  private virtual = false
  private source = '$main-display'
  private identity?: string
  private files?: Transfer | null
  private preferences?: Quality
  private audio?: AudioContext | null
  private nextSound = 0

  // A selection owns its decoder and its pending paints. Switching tabs
  // or displays invalidates the generation, including pending JPEG promises.
  private generation = 0
  private clock = 0
  private lastDrawn = 0
  private failures = 0
  private software = false
  private frames = new Map<number, Frame>()
  private info: Header | null = null
  private decoder?: VideoDecoder | null
  private signature?: string
  private staged?: { picture: VideoFrame; item: Frame } | null
  private watchdog?: number
  private decoderIdle?: number
  private afterDrain?: 'waiting' | 'requested'
  private primer?: EncodedVideoChunk[]
  private boundary?: number | null
  private drainTimer?: number

  private viewport = new LocalViewport()
  private resize!: ResizeObserver
  private focused = false
  private readOnly = false
  private inputPaused = false
  private physical = false
  private inputWarning?: string
  private lastMove = -Infinity
  private wheelDelta = 0
  private wheelTime = 0
  private down?: (Pointer & { button: number; start: Point }) | null
  private pan?: (Pointer & { width: number; height: number }) | null
  releaseKeys!: () => void

  constructor(
    root: HTMLElement,
    request: ViewerRequest | null,
    done: (reason: string) => void,
    confirmClipboard: (viewer: Viewer) => void,
  ) {
    this.root = root
    this.done = done
    this.find = elements(root)
    this.canvas = this.find('canvas')
    this.paint = this.canvas.getContext('2d', { alpha: false })!
    this.stage = this.find('.stage')
    this.msg = this.find('.stage p')
    this.targets = this.find('.targets')
    this.transport = this.find('.transport')
    this.targets.onchange = () => this.select(this.targets.value)
    this.find('.reload').onclick = () => {
      if (!this.online || this.suspended || this.resuming) return
      // An OS can reuse a window ID. Wait for its current app and title
      // before asking the peer to focus or capture it again.
      this.clear('正在确认原画面…')
      this.requestSources()
    }
    this.find('.end').onclick = () => this.close()
    this.bindViewport()
    this.tune = this.find('.tune')
    this.quality = this.find('.quality')
    this.tune.onclick = () => {
      this.quality.hidden = !this.quality.hidden
      this.tune.setAttribute('aria-expanded', String(!this.quality.hidden))
    }
    const form = this.quality.elements
    const presets = this.quality.querySelectorAll<HTMLButtonElement>('.presets button')
    const field = (key: string) => form.namedItem(key) as HTMLSelectElement
    const reflectPreset = () => {
      for (const button of presets) {
        const selected = Object.entries(button.dataset).every(([key, value]) => field(key).value === value)
        button.setAttribute('aria-pressed', String(selected))
      }
    }
    for (const button of presets)
      button.onclick = () => {
        for (const [key, value] of Object.entries(button.dataset)) field(key).value = value ?? ''
        reflectPreset()
      }
    this.quality.onchange = reflectPreset
    if (typeof VideoDecoder === 'undefined') {
      form.codec.value = 'jpeg'
      form.codec.disabled = true
      this.preferences = {
        type: 'tune',
        quality: form.quality.value,
        edge: Number(form.edge.value),
        fps: Number(form.fps.value),
        codec: 'jpeg',
      }
    }
    reflectPreset()
    this.quality.onsubmit = (e) => {
      e.preventDefault()
      this.preferences = {
        type: 'tune',
        quality: form.quality.value,
        edge: Number(form.edge.value),
        fps: Number(form.fps.value),
        codec: form.codec.value,
      }
      this.send('tune', JSON.stringify(this.preferences))
    }
    this.sound = this.find('.sound')
    this.sound.onclick = async () => {
      if (this.audio) {
        this.stopAudio()
        return
      }
      let audio: AudioContext | undefined
      try {
        audio = this.audio = new AudioContext({ latencyHint: 'interactive' })
        await audio.resume()
        if (audio !== this.audio) return
        if (!this.send('sound', JSON.stringify({ type: 'sound', enabled: true }))) {
          this.stopAudio(false)
          return
        }
        this.nextSound = 0
        this.sound.textContent = '停止收听'
      } catch {
        if (audio && audio !== this.audio) return
        this.stopAudio(false)
        message.error('无法启动本机音频播放。')
      }
    }
    this.clip = this.find('.clip')
    this.clip.onclick = () => {
      if (this.clipboard !== 'off') this.stopClipboard()
      else if (this.online && !this.backgrounded) {
        this.releaseKeys()
        confirmClipboard(this)
      }
    }
    this.bindInput()
    this.editor = this.find('.tab-editor')
    this.picker = new SourcePicker(this.find, this.targets, this.releaseKeys, (id) => this.select(id))
    this.trend = new TrendPanel(this.find, this.releaseKeys)
    const url = stream('viewer')
    const ws = (this.ws = new WebSocket(url))
    document.addEventListener('visibilitychange', this.syncPicture)
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => {
      ws.send(JSON.stringify(request))
      request = null
    }
    ws.onmessage = (event) => {
      if (this.closed) return
      try {
        if (typeof event.data === 'string') this.event(JSON.parse(event.data))
        else this.frame(event.data)
      } catch {
        this.recover()
      }
    }
    ws.onclose = () => {
      // Before the socket opens, no pairing request has reached the relay.
      const message = request ? '无法连接本机画面服务，请检查本地网络权限或重启客户端。' : '连接已结束，请检查服务和登录状态。'
      request = null
      this.close(message)
    }
  }
  send(kind: string, body = '') {
    if (this.closed || this.ws.readyState !== WebSocket.OPEN) return false
    this.ws.send(JSON.stringify({ kind, body }))
    return true
  }
  clear(message: string) {
    this.releaseKeys?.()
    this.generation++
    this.info = this.down = null
    this.updateInput()
    this.msg.textContent = message
    this.msg.hidden = false
    this.canvas.hidden = true
    this.canvas.width = 1
    this.transport.textContent = ''
    this.trend.reset()
    this.picker.panel.close()
    this.cancelPresentation()
    this.frames.clear()
    if (this.decoder && this.decoder.state !== 'closed') this.decoder.close()
    this.decoder = null
    this.afterDrain = undefined
    this.primer = undefined
    clearTimeout(this.decoderIdle)
    clearTimeout(this.watchdog)
  }
  close(reason = '') {
    if (this.closed) return
    this.editor.close()
    this.setFocus(false)
    this.releaseKeys()
    this.stopAudio()
    window.removeEventListener('blur', this.releaseKeys)
    document.removeEventListener('visibilitychange', this.syncPicture)
    this.closed = true
    this.files?.dispose()
    this.resize.disconnect()
    this.clear('')
    this.ws.close()
    this.root.remove()
    this.done(reason)
  }
  background(hidden: boolean) {
    if (hidden) {
      this.editor.close()
      this.picker.panel.close()
      this.find<HTMLInputElement>('.type-text input').value = ''
      this.setFocus(false)
      this.releaseKeys()
      this.stopAudio()
      this.stopClipboard()
      if (!this.canSuspend) this.trend.reset()
    }
    this.backgrounded = hidden
    this.syncPicture()
  }
  // Minimizing the viewer pauses video, not the connection or transfers.
  // Merely losing focus must not pause the stream. A hidden tab stays paused
  // when the application returns to the foreground.
  private syncPicture = () => {
    if (this.closed || !this.online || !this.canSuspend) return
    const pause = this.backgrounded || document.hidden
    if (pause === this.suspended) return
    if (pause) {
      this.clear('已暂停')
      this.suspended = true
      this.send('suspend')
    } else {
      this.suspended = false
      if (!this.resuming) this.requestSources()
    }
  }
  private requestSources() {
    this.targets.disabled = this.find<HTMLButtonElement>('.reload').disabled = true
    this.resuming = true
    this.send('list', 'spark-desktop/2')
  }
  select(id: string) {
    const option = this.targets.selectedOptions[0]
    if (this.targets.disabled || !option || option.value !== id) return
    this.chooseRequired = false
    const identity = option.dataset.sourceKey
    if (this.source !== id || this.identity !== identity) {
      this.viewport.reset()
      this.find<HTMLInputElement>('.type-text input').value = ''
    }
    this.identity = identity
    if (this.suspended) {
      this.source = id
      return
    }
    this.clear('正在请求画面…')
    this.source = id
    this.failures = 0
    this.inputWarning = undefined
    this.send('select', id)
  }
  event({ kind, body }: { kind: string; body: string }) {
    if (kind === 'pending') this.clear(body)
    else if (kind === 'connected') {
      this.onConnected?.(body)
      this.online = true
      this.canSuspend = this.suspended = false
      this.clear('连接成功，正在获取画面列表…')
      this.requestSources()
    } else if (kind === 'stats') {
      if (this.online && this.info && !this.backgrounded && !this.suspended) this.trend.update(JSON.parse(body))
    } else if (kind === 'aux') {
      this.aux(JSON.parse(body))
    } else if (kind === 'locked' || kind === 'offline') {
      this.editor.close()
      this.setFocus(false)
      this.files?.dispose()
      this.files = null
      this.tune.hidden = this.quality.hidden = true
      this.stopAudio(false)
      this.sound.hidden = true
      this.clip.hidden = true
      this.setClipboard('off')
      this.online = false
      this.targets.disabled = this.find<HTMLButtonElement>('.reload').disabled = true
      this.picker.button.hidden = true
      this.clear(body)
    } else if (kind === 'ended') this.close(body)
    else if (kind === 'problem') {
      message.error(body)
      this.clear('画面不可用')
    } else if (kind === 'receipt') {
      const { reason } = JSON.parse(body)
      if (reason && reason !== this.inputWarning) message.warning(reason)
      this.inputWarning = reason
    } else if (kind === 'targets') {
      this.picker.panel.close()
      const indexes = new Map<string, HTMLOptionElement>()
      const add = (id: string, app: string, title: string) => {
        if (typeof id !== 'string' || !id || indexes.has(id)) return
        const label = [app, title].filter(Boolean).join(' · ') || '未命名窗口'
        const option = new Option(label, id)
        option.dataset.sourceKey = JSON.stringify([app, title])
        indexes.set(id, option)
      }
      add('$main-display', this.virtual ? '虚拟显示器' : '主显示器', '')
      for (const t of JSON.parse(body) || []) if (t) add(t.id, t.app, t.title)
      this.targets.replaceChildren(...indexes.values())
      this.picker.button.hidden = indexes.size < 2
      this.targets.disabled = this.find<HTMLButtonElement>('.reload').disabled = false
      // Never silently switch to sharing the full display when a specific
      // window vanished while the transport was reconnecting.
      this.targets.value = this.source
      if (
        this.chooseRequired ||
        !indexes.has(this.source) ||
        (this.identity && this.identity !== indexes.get(this.source)?.dataset.sourceKey)
      ) {
        if (this.canSuspend && !this.suspended && !this.chooseRequired) this.send('suspend')
        this.chooseRequired = true
        this.find<HTMLInputElement>('.type-text input').value = ''
        this.targets.selectedIndex = -1
        message.warning('原画面已关闭或变更，请重新选择。')
        this.clear('请选择画面')
      } else if (this.resuming) this.select(this.source)
      this.resuming = false
    }
  }
  stopAudio(notify = true) {
    if (!this.audio) return
    this.audio.close().catch(() => {})
    this.audio = null
    this.sound.textContent = '收听声音'
    if (notify) this.send('sound', JSON.stringify({ type: 'sound', enabled: false }))
  }
  playAudio(data: string) {
    const ctx = this.audio
    if (!ctx || ctx.state !== 'running' || typeof data !== 'string' || data.length > 900) return
    if (this.nextSound - ctx.currentTime > 0.18) return
    let bytes
    try {
      bytes = atob(data)
    } catch {
      return
    }
    if (bytes.length !== 640) return
    const buffer = ctx.createBuffer(1, 640, 16000),
      pcm = buffer.getChannelData(0)
    for (let i = 0; i < 640; i++) {
      const u = 255 ^ bytes.charCodeAt(i)
      const value = (((u & 15) * 8 + 132) << ((u >> 4) & 7)) - 132
      pcm[i] = (u & 128 ? -value : value) / 32768
    }
    const source = ctx.createBufferSource()
    source.buffer = buffer
    source.connect(ctx.destination)
    const when = Math.max(ctx.currentTime + 0.025, this.nextSound)
    source.start(when)
    this.nextSound = when + 0.04
  }
  startClipboard() {
    if (!this.online || this.backgrounded || this.clip.hidden || this.clipboard !== 'off') return
    if (this.send('clip', 'on')) this.setClipboard('pending')
  }
  private stopClipboard() {
    // The native hub reserves the clipboard before the host replies.
    // Release that reservation even if we leave the tab before its ACK.
    if (this.clipboard === 'off') return
    this.send('clip', 'off')
    this.setClipboard('off')
  }
  private setClipboard(state: 'off' | 'pending' | 'on') {
    this.clipboard = state
    this.clip.textContent = state === 'on' ? '停止同步剪贴板' : state === 'pending' ? '取消同步请求' : '开启剪贴板'
  }
  aux(msg: AuxMessage) {
    if (msg.type === 'hello') {
      this.virtual = !!msg.virtual
      if (msg.readOnly && !this.readOnly) this.releaseKeys()
      this.readOnly = !!msg.readOnly
      this.updateInput()
      this.canSuspend = !!msg.suspend
      if (this.backgrounded) this.background(true)
      else this.syncPicture()
      this.sound.hidden = !msg.sound
      this.tune.hidden = !msg.tune
      if (msg.tune && this.preferences) this.send('tune', JSON.stringify(this.preferences))
      this.physical = msg.keyboard === 'physical'
      this.clip.hidden = !msg.clipboard
      if (!msg.clipboard) this.setClipboard('off')
    } else if (msg.type === 'sound') {
      if (!msg.enabled) this.stopAudio(false)
      if (msg.revoked) this.sound.hidden = true
      if (msg.error) message.error(msg.error)
    } else if (msg.type === 'audio') {
      this.playAudio(msg.data)
    } else if (msg.type === 'tuned') {
      this.quality.hidden = true
      this.tune.setAttribute('aria-expanded', 'false')
      if (this.targets.value === this.source) this.select(this.source)
    } else if (msg.type === 'share') {
      this.files?.dispose(!msg.files)
      this.files = msg.files ? new Transfer(this.root, (msg) => this.send('file', JSON.stringify(msg))) : null
    } else if (msg.type === 'file') {
      this.files?.receive(msg)
    } else if (msg.type === 'clipState') {
      if (msg.revoked) this.clip.hidden = true
      if (msg.revoked || !msg.enabled) this.setClipboard('off')
      else if (this.clipboard === 'pending') this.setClipboard('on')
    }
  }
  recover() {
    if (this.closed || !this.online) return
    if (++this.failures > 3) {
      if (!this.tune.hidden && this.quality.elements.codec.value !== 'jpeg') {
        this.quality.elements.codec.value = 'jpeg'
        this.quality.requestSubmit()
        return
      }
      message.error('无法解码，请更新客户端或切换画面。')
      this.clear('画面不可用')
      if (this.canSuspend && !this.suspended) this.send('suspend')
      return
    }
    this.clear('正在恢复画面…')
    this.send('refresh')
  }
  cancelPresentation() {
    if (this.boundary != null) cancelAnimationFrame(this.boundary)
    this.boundary = null
    clearTimeout(this.drainTimer)
    this.staged?.picture.close()
    this.staged = null
  }
  drainPicture() {
    const staged = this.staged
    this.staged = null
    this.cancelPresentation()
    if (!staged) return
    try {
      this.present(staged.picture, staged.item)
    } catch {
      this.recover()
    } finally {
      staged.picture.close()
    }
  }
  // Don't overwrite an unpainted picture just because two TCP messages
  // arrived in one display interval. Only a decoded surface may wait; never
  // drop an encoded reference. Bound the hold on slow/hidden displays.
  present(picture: VideoFrame, item: Frame) {
    if (this.closed || this.generation !== item.generation) return
    if (document.hidden || !picture.clone) {
      this.cancelPresentation()
      this.draw(picture, item)
      return
    }
    if (this.boundary != null) {
      if (this.staged) {
        this.send('seen', this.staged.item.meta.id)
        this.staged.picture.close()
      } else {
        this.drainTimer = setTimeout(() => this.drainPicture(), 3)
      }
      this.staged = { picture: picture.clone(), item }
      return
    }
    this.draw(picture, item)
    this.boundary = requestAnimationFrame(() => {
      if (!this.staged) {
        this.boundary = null
        return
      }
      clearTimeout(this.drainTimer)
      this.drainTimer = setTimeout(() => this.drainPicture(), 0)
    })
  }
  draw(picture: ImageBitmap | VideoFrame, item: Frame) {
    const { meta, id, generation } = item
    if (this.closed || this.generation !== generation) return
    if (id > this.lastDrawn || !this.lastDrawn) {
      const w = 'displayWidth' in picture ? picture.displayWidth : picture.width
      const h = 'displayHeight' in picture ? picture.displayHeight : picture.height
      if (!w || !h || w > 8192 || h > 8192 || w * h > 24000000) throw Error()
      const resize = this.canvas.width !== w || this.canvas.height !== h
      const first = !this.info
      const formatChanged = this.info?.codec !== meta.codec
      if (resize) {
        this.canvas.width = w
        this.canvas.height = h
      }
      this.paint.drawImage(picture, 0, 0, w, h)
      this.send('shown', meta.id)
      this.lastDrawn = id
      this.info = meta
      this.failures = 0
      this.msg.hidden = true
      this.canvas.hidden = false
      if (first || resize) this.placePicture()
      if (first) this.updateViewControls()
      if (resize || formatChanged) {
        this.transport.textContent = ['中转', w + ' × ' + h, meta.codec === 'avc' ? 'H.264' : 'JPEG'].join(' · ')
      }
    } else this.send('seen', meta.id)
  }
  // Hardware decoders can keep a frame in flight continuously. Measure
  // lack of output, not the time since the queue was last empty.
  private watchDecoder(stalled: () => void) {
    clearTimeout(this.watchdog)
    clearTimeout(this.decoderIdle)
    if (!this.frames.size) return
    this.watchdog = setTimeout(stalled, this.software ? 2500 : 1200)
    // Some WebKit decoders retain four decoded pictures, exactly the
    // sender's initial window. Return credit once, without claiming a paint.
    this.decoderIdle = setTimeout(() => {
      const decoder = this.decoder
      if (!decoder || decoder.decodeQueueSize !== 0 || this.frames.size > 4 || this.afterDrain) return
      const last = Array.from(this.frames.values()).at(-1)
      if (!last) return
      this.send('seen', last.meta.id)
      // A static desktop may not produce the fifth frame. Drain only if
      // output is still idle; leave the hard stall deadline in place.
      this.decoderIdle = setTimeout(() => {
        if (decoder !== this.decoder || decoder.decodeQueueSize || this.frames.size > 4) return
        this.afterDrain = 'waiting'
        decoder.flush().catch(() => {
          if (decoder === this.decoder) stalled()
        })
      }, 300)
    }, 140)
  }
  frame(buffer: ArrayBuffer) {
    const len = new DataView(buffer).getUint32(0)
    if (len > 16384 || buffer.byteLength <= 4 + len) throw Error()
    const meta: Header = JSON.parse(frameHeader.decode(new Uint8Array(buffer, 4, len)))
    if (
      !this.online ||
      this.suspended ||
      this.resuming ||
      this.chooseRequired ||
      this.failures > 3 ||
      meta.source !== this.source
    ) {
      this.send('seen', meta.id)
      return
    }
    const generation = this.generation
    const item = { meta, id: ++this.clock, generation }
    const bytes = new Uint8Array(buffer, 4 + len)
    const bad = () => {
      if (this.generation !== generation) return
      if (meta.codec === 'avc') this.software = true
      this.recover()
    }
    if (meta.codec === 'jpeg') {
      this.primer = undefined
      createImageBitmap(new Blob([bytes], { type: 'image/jpeg' }))
        .then((bitmap) => {
          try {
            this.draw(bitmap, item)
          } finally {
            bitmap.close()
          }
        })
        .catch(bad)
      return
    }
    const headers = meta.avcParameterSets || []
    // After a flush, re-prime the decoder locally if we have the entire short
    // chain starting at a keyframe. Past timestamps no longer have entries in
    // frames, so these pictures cannot be drawn or acknowledged a second time.
    if (
      !headers.length &&
      this.decoder &&
      this.afterDrain === 'waiting' &&
      !this.frames.size &&
      this.primer?.length &&
      this.info?.instance === meta.instance
    ) {
      this.afterDrain = undefined
      for (const chunk of this.primer) this.decoder.decode(chunk)
    }
    // A reset already requested a keyframe. Deltas still in transit belong
    // to the old decoder and must not consume the remaining recovery attempts.
    if (!headers.length && (!this.decoder || this.afterDrain)) {
      this.send('seen', meta.id)
      // flush() requires a sync frame. Request it only when motion resumes,
      // not on every idle desktop or for each in-flight delta.
      if (this.afterDrain === 'waiting') {
        this.afterDrain = 'requested'
        this.send('refresh')
      }
      return
    }
    const sets = headers.map((b) => Uint8Array.from(atob(b), (c) => c.charCodeAt(0)))
    if (sets.length) {
      this.afterDrain = undefined
      this.primer = []
      const codec = 'avc1.' + Array.from(sets[0]!.slice(1, 4), (n) => n.toString(16).padStart(2, '0')).join('')
      const signature = headers.join(',')
      if (!this.decoder || this.signature !== signature) {
        if (this.decoder) {
          this.decoder.close()
          this.frames.clear()
          clearTimeout(this.watchdog)
        }
        this.signature = signature
        this.decoder = new VideoDecoder({
          output: (picture) => {
            try {
              const pending = this.frames.get(picture.timestamp)
              if (!pending) return
              if (!this.afterDrain) this.primer = undefined
              this.frames.delete(picture.timestamp)
              this.watchDecoder(bad)
              this.present(picture, pending)
            } catch {
              bad()
            } finally {
              picture.close()
            }
          },
          error: bad,
        })
        this.decoder.configure({
          codec,
          optimizeForLatency: true,
          hardwareAcceleration: this.software ? 'prefer-software' : 'no-preference',
        })
      }
    }
    if (!this.decoder || this.frames.size >= 16) throw Error()
    this.frames.set(item.id, item)
    if (this.frames.size === 1) this.watchDecoder(bad)
    const chunk = new EncodedVideoChunk({
      type: sets.length ? 'key' : 'delta',
      timestamp: item.id,
      data: annexB(bytes, sets),
    })
    if (this.primer) {
      // At most the four retained frames, never a full video history.
      const size = this.primer.reduce((sum, part) => sum + part.byteLength, chunk.byteLength)
      if (this.primer.length < 4 && size <= 1_500_000) this.primer.push(chunk)
      else this.primer = undefined
    }
    this.decoder.decode(chunk)
  }
  setFocus(enabled: boolean) {
    if (this.focused === enabled || (enabled && (!this.online || this.backgrounded || this.root.hidden))) return
    this.releaseKeys()
    this.focused = enabled
    $('desktop').toggleAttribute('data-focus', enabled)
    const button = this.find('.focus-view')
    button.setAttribute('aria-pressed', String(enabled))
    button.textContent = enabled ? '还原' : '专注'
    this.placePicture()
  }
  bindViewport() {
    this.find('.focus-view').onclick = () => this.setFocus(!this.focused)
    const screen = this.find('.screen'),
      full = this.find('.full')
    full.onclick = async () => {
      try {
        if (document.fullscreenElement) await document.exitFullscreen()
        else await screen.requestFullscreen()
        this.canvas.focus({ preventScroll: true })
      } catch {
        message.warning('当前环境无法切换全屏。')
      }
    }
    screen.onfullscreenchange = () => {
      full.textContent = document.fullscreenElement === screen ? '退出全屏' : '全屏'
    }
    this.find('.zoom-in').onclick = () => this.setZoom(this.viewport.level + 1)
    this.find('.zoom-out').onclick = () => this.setZoom(this.viewport.level - 1)
    this.find('.zoom-reset').onclick = () => this.setZoom(0)
    this.resize = new ResizeObserver(() => {
      this.cancelPointer()
      this.placePicture()
    })
    this.resize.observe(this.stage)
  }
  setZoom(level: number, x?: number, y?: number) {
    if (!this.info) return
    this.cancelPointer()
    this.viewport.zoom(level, x, y)
    this.placePicture()
    this.updateViewControls()
  }
  placePicture() {
    if (!this.info) return
    const stage = this.stage.getBoundingClientRect()
    if (!stage.width || !stage.height) return
    const c = this.canvas
    const box = this.viewport.layout(stage.width, stage.height, c.width, c.height)
    c.style.width = box.width + 'px'
    c.style.height = box.height + 'px'
    c.style.transform = 'translate(' + box.left + 'px,' + box.top + 'px)'
  }
  updateViewControls() {
    const { level, scale } = this.viewport,
      local = this.readOnly || this.inputPaused
    this.find<HTMLButtonElement>('.zoom-in').disabled = !this.info || level === LocalViewport.levels.length - 1
    this.find<HTMLButtonElement>('.zoom-out').disabled = this.find<HTMLButtonElement>('.zoom-reset').disabled =
      !this.info || level === 0
    this.find('.zoom-reset').textContent = level ? scale + '× · 还原' : '适应'
    this.canvas.classList.toggle('can-pan', local && level > 0)
    const hint = this.find('.view-hint')
    hint.textContent = hint.title = !this.info
      ? ''
      : local
        ? '滚轮缩放 · 拖动平移'
        : level
          ? '按住中键平移，或暂停键鼠后拖动'
          : '仅缩放本地画面'
  }
  cancelPointer() {
    this.down = this.pan = null
    this.canvas.classList.remove('panning')
  }
  get canInput() {
    return (
      this.info &&
      this.online &&
      !this.closed &&
      !this.suspended &&
      !this.backgrounded &&
      !this.inputPaused &&
      !this.readOnly &&
      !this.editor.open &&
      !this.picker.panel.open &&
      !this.trend.panel.open &&
      !this.root.hidden &&
      !$('control').hidden
    )
  }
  updateInput() {
    const locked = !this.online || this.readOnly || this.inputPaused
    const toggle = this.find('.pause-input'),
      state = this.find('.input-state')
    this.find('.focus-view').hidden = !this.online
    toggle.hidden = !this.online || this.readOnly
    toggle.textContent = this.inputPaused ? '恢复键鼠' : '暂停键鼠'
    toggle.setAttribute('aria-pressed', String(this.inputPaused))
    this.updateViewControls()
    this.find('.keys').hidden = locked
    state.hidden = !this.online || !locked
    state.textContent = this.readOnly ? '仅查看' : this.inputPaused ? '键鼠已暂停' : ''
    this.canvas.setAttribute('aria-label', locked ? '远程画面，' + state.textContent : '远程画面，点击后可操作键鼠')
    if (locked) {
      this.find('.keyboard').hidden = true
      this.find('.keys').setAttribute('aria-expanded', 'false')
      this.find<HTMLInputElement>('.type-text input').value = ''
    }
  }
  gesture(name: string, ...values: (number | string | boolean)[]) {
    if (!this.info || !this.canInput) return
    const gesture = { [name]: Object.fromEntries(values.map((v, i) => ['_' + i, v])) }
    this.send(
      'action',
      JSON.stringify({ id: crypto.randomUUID(), instance: this.info.instance, frame: this.info.id, gesture }),
    )
  }
  bindInput() {
    const c = this.canvas
    this.find('.pause-input').onclick = () => {
      if (this.readOnly || !this.online || this.closed) return
      // Release held physical keys before blocking all further gestures.
      this.releaseKeys()
      this.inputPaused = !this.inputPaused
      this.updateInput()
    }
    const pos = (e: MouseEvent): Point => {
      const r = c.getBoundingClientRect(),
        unit = (x: number) => Math.max(0, Math.min(1, x))
      return [unit((e.clientX - r.left) / r.width), unit((e.clientY - r.top) / r.height)]
    }
    // WKWebView reports trackpad pinches as gesture events, not wheel input.
    // Keep the point under the fingers fixed in remote image coordinates.
    let pinch: { scale: number; center: Point } | null = null
    c.addEventListener('gesturestart', (e) => {
      if (!this.info) return
      e.preventDefault()
      this.cancelPointer()
      pinch = { scale: this.viewport.scale, center: pos(e) }
    })
    c.addEventListener('gesturechange', (e) => {
      if (!pinch || !Number.isFinite(e.scale)) return
      e.preventDefault()
      const scale = pinch.scale * e.scale,
        levels = LocalViewport.levels
      const level = levels.reduce(
        (best, s, i) => (Math.abs(s - scale) < Math.abs(levels[best]! - scale) ? i : best),
        0,
      )
      if (this.viewport.level !== level) this.setZoom(level, ...pinch.center)
    })
    c.addEventListener('gestureend', (e) => {
      if (pinch) e.preventDefault()
      pinch = null
    })
    c.oncontextmenu = c.onauxclick = (e) => e.preventDefault()
    c.onpointerdown = (e) => {
      if (!e.isPrimary || !this.info) return
      if (e.button === 1 || ((this.inputPaused || this.readOnly) && e.button === 0)) {
        e.preventDefault()
        this.cancelPointer()
        if (!this.viewport.level) return
        const { width, height } = c.getBoundingClientRect()
        c.setPointerCapture(e.pointerId)
        this.pan = { id: e.pointerId, x: e.clientX, y: e.clientY, width, height }
        c.classList.add('panning')
        return
      }
      if (!this.canInput || this.pan || ![0, 2].includes(e.button)) return
      c.focus({ preventScroll: true })
      c.setPointerCapture(e.pointerId)
      this.down = { id: e.pointerId, button: e.button, x: e.clientX, y: e.clientY, start: pos(e) }
    }
    c.onpointerup = (e) => {
      if (this.pan?.id === e.pointerId) {
        this.cancelPointer()
        return
      }
      const d = this.down
      if (!d || d.id !== e.pointerId) return
      this.down = null
      if (d.button === 2) this.gesture('secondaryClick', ...pos(e))
      else if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 4) this.gesture('padDrag', ...d.start, ...pos(e))
      else this.gesture('click', ...pos(e))
    }
    c.onlostpointercapture = c.onpointercancel = (e) => {
      if (this.down?.id === e.pointerId || this.pan?.id === e.pointerId) this.cancelPointer()
    }
    c.onpointermove = (e) => {
      const p = this.pan
      if (p?.id === e.pointerId) {
        this.viewport.x -= (e.clientX - p.x) / p.width
        this.viewport.y -= (e.clientY - p.y) / p.height
        p.x = e.clientX
        p.y = e.clientY
        this.placePicture()
        return
      }
      if (!this.canInput || p || this.down || e.buttons || !e.isPrimary || e.timeStamp - this.lastMove < 24) return
      this.lastMove = e.timeStamp
      this.gesture('pointerMove', ...pos(e))
    }
    c.addEventListener(
      'wheel',
      (e) => {
        e.preventDefault()
        if (this.pan || !this.info) return
        const pixels = e.deltaMode === 1 ? 32 : e.deltaMode === 2 ? c.clientHeight : 1
        if (this.inputPaused || this.readOnly) {
          if (e.timeStamp - this.wheelTime > 300) this.wheelDelta = 0
          this.wheelTime = e.timeStamp
          this.wheelDelta = (this.wheelDelta || 0) + e.deltaY * pixels
          if (Math.abs(this.wheelDelta) >= 48) {
            this.setZoom(this.viewport.level - Math.sign(this.wheelDelta), ...pos(e))
            this.wheelDelta = 0
          }
          return
        }
        if (!this.canInput) return
        const d = Math.round((-e.deltaY * pixels * 10000) / c.clientHeight)
        if (d) this.gesture('scrollPixels', ...pos(e), Math.min(12000, Math.max(-12000, d)))
      },
      { passive: false },
    )
    const down = new Set<string>()
    this.releaseKeys = () => {
      this.cancelPointer()
      for (const code of down) this.gesture('keyEvent', code, false)
      down.clear()
    }
    window.addEventListener('blur', this.releaseKeys)
    c.onblur = this.releaseKeys
    c.onkeyup = (e) => {
      if (down.delete(e.code)) {
        e.preventDefault()
        this.gesture('keyEvent', e.code, false)
      }
    }
    c.onkeydown = (e) => {
      if (!this.canInput || e.isComposing || e.keyCode === 229 || e.key === 'Process' || e.key === 'Dead') return
      const simple: Record<string, string> = {
        Enter: '↩',
        Backspace: '⌫',
        Delete: 'Del',
        ArrowUp: '↑',
        ArrowDown: '↓',
        ArrowLeft: '←',
        ArrowRight: '→',
        Escape: 'Esc',
        Space: 'space',
        Minus: '-',
        Equal: '=',
        BracketLeft: '[',
        BracketRight: ']',
        Backslash: '\\',
        Semicolon: ';',
        Quote: "'",
        Comma: ',',
        Period: '.',
        Slash: '/',
        Backquote: '`',
      }
      if (this.physical && e.code && !['Unidentified', 'Fn'].includes(e.code)) {
        if ((e.code === 'Delete' && e.ctrlKey && e.altKey) || (e.repeat && !down.has(e.code))) return
        e.preventDefault()
        down.add(e.code)
        this.gesture('keyEvent', e.code, true)
        return
      }
      if ([...e.key].length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault()
        this.gesture('manualText', e.key)
        return
      }
      const code = e.code || e.key
      const key =
        simple[code] ||
        (/^Key[A-Z]$/.test(code)
          ? code.slice(-1).toLowerCase()
          : /^Digit\d$/.test(code)
            ? code.slice(-1)
            : /^(F\d{1,2}|Numpad\w+|Insert|Tab|Home|End|PageUp|PageDown|CapsLock|NumLock)$/.test(code)
              ? code
              : '')
      if (!key) return
      e.preventDefault()
      this.gesture(
        'manualKey',
        [e.ctrlKey && '⌃', e.metaKey && '⌘', e.altKey && '⌥', e.shiftKey && '⇧', key].filter(Boolean).join('|'),
      )
    }
    const panel = this.find('.keyboard'),
      toggle = this.find('.keys')
    toggle.onclick = () => {
      panel.hidden = !panel.hidden
      toggle.setAttribute('aria-expanded', String(!panel.hidden))
    }
    const shortcuts: Record<string, string> = {
      复制: '⌘|c',
      粘贴: '⌘|v',
      撤销: '⌘|z',
      全选: '⌘|a',
      任务管理器: '⌃|⇧|Esc',
      切换应用: '⌥|Tab',
      显示桌面: 'Win|d',
      切换输入法: 'inputSource',
      关闭窗口: '⌥|F4',
      Esc: 'Esc',
      Tab: 'Tab',
      Del: 'Del',
      Home: 'Home',
      End: 'End',
      PgUp: 'PageUp',
      PgDn: 'PageDown',
    }
    for (let k = 1; k <= 24; k++) shortcuts['F' + k] = 'F' + k
    for (const [label, key] of Object.entries(shortcuts)) {
      const action = document.createElement('button')
      action.textContent = label
      action.className = 'light'
      action.onclick = () => {
        this.gesture('manualKey', key)
        c.focus()
      }
      this.find('.shortcuts').append(action)
    }
    const form = this.find('.type-text'),
      input = form.querySelector('input')!
    form.onsubmit = (e) => {
      e.preventDefault()
      if (!this.canInput || !input.value) return
      this.gesture('manualText', input.value)
      input.value = ''
    }
  }
}
