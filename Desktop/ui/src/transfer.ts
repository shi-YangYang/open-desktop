import { message } from '@ui'
import { stream } from './native'
import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'
import { $, elements } from './dom'
import { FileSpool } from './fileSpool'

const blockSize = 24 * 1024,
  windowSize = 4
type FileMeta = { name: string; size: number; sha: string }
export type FilePacket = { type: 'file'; id: string } & FileMessage
type FileMessage =
  | ({ op: 'offer' } & FileMeta)
  | { op: 'chunk'; offset: number; data: string }
  | { op: 'ack'; offset: number }
  | { op: 'accept' | 'end' | 'verified' | 'cancel' }
type Job = { id: string; name: string; size: number; pos: number }
type Outgoing = Job & {
  file: File
  state: 'reading' | 'offered' | 'sending' | 'sent'
  acked: number
  pumping?: boolean
}
type Invitation = Job & FileMeta & { state: 'invited' | 'opening' }
type Incoming = Job &
  FileMeta & {
    state: 'receiving' | 'checking' | 'verified' | 'saving'
    pending: number
    spool: FileSpool
    hash: ReturnType<typeof sha256.create>
  }
type TransferJob = Outgoing | Invitation | Incoming

function fileName(name: unknown) {
  if (
    typeof name !== 'string' ||
    !name.trim() ||
    name.length > 180 ||
    /[\\/:*?"<>|\x00-\x1f\u202a-\u202e\u2066-\u2069]/u.test(name) ||
    /[. ]$/.test(name) ||
    /^(con|prn|aux|nul|lpt[1-9]|com[1-9])(\.|$)/i.test(name)
  )
    return ''
  return name
}

// The same bounded protocol is used in either direction. At most four
// unacknowledged chunks; neither side ever receives a remote filesystem path.
export class Transfer {
  private job: TransferJob | null = null
  private disposed = false
  private timer?: number
  private readonly root: HTMLElement
  private readonly send: (packet: FilePacket) => void
  private readonly info: HTMLElement
  private readonly progress: HTMLProgressElement
  private readonly picker: HTMLInputElement
  private readonly pick: HTMLButtonElement
  private readonly ok: HTMLButtonElement
  private readonly cancel: HTMLButtonElement
  private readonly save: HTMLButtonElement

  constructor(parent: HTMLElement, send: (packet: FilePacket) => void) {
    this.send = send
    this.root = $<HTMLTemplateElement>('file-template').content.firstElementChild!.cloneNode(true) as HTMLElement
    parent.append(this.root)
    const find = elements(this.root)
    this.info = find('p')
    this.progress = find('progress')
    this.picker = find('input')
    this.pick = find('.choose')
    this.ok = find('.accept')
    this.cancel = find('.reject')
    this.save = find('.save')
    this.pick.onclick = () => this.picker.click()
    this.picker.onchange = () => {
      const file = this.picker.files?.[0]
      this.picker.value = ''
      if (file) this.offer(file)
    }
    this.ok.onclick = () => this.accept()
    this.cancel.onclick = () => this.abort('传输已取消', 'info')
    this.save.onclick = () => this.download()
  }
  reset(text = '', type: 'success' | 'error' | 'info' = 'error') {
    clearTimeout(this.timer)
    if (this.job && 'spool' in this.job) void this.job.spool.discard()
    this.job = null
    this.info.textContent = ''
    if (text) message[type](text)
    this.pick.disabled = false
    this.cancel.hidden = this.ok.hidden = this.save.hidden = this.progress.hidden = true
    this.progress.value = 0
  }
  dispose() {
    this.reset()
    this.root.remove()
    this.disposed = true
  }
  abort(text: string, type: 'error' | 'info' = 'error') {
    if (this.job && !['reading', 'verified', 'saving'].includes(this.job.state)) this.packet({ op: 'cancel' })
    this.reset(text, type)
  }
  packet(message: FileMessage) {
    if (this.job) this.send({ type: 'file', id: this.job.id, ...message })
  }
  touch() {
    clearTimeout(this.timer)
    this.timer = setTimeout(() => this.abort('文件传输已超时'), 60000)
  }
  show(job: TransferJob, message: string) {
    this.job = job
    this.touch()
    this.info.textContent = message + ' · ' + job.name + ' · ' + job.size.toLocaleString() + ' B'
    this.pick.disabled = true
    this.cancel.hidden = false
    this.cancel.textContent = '取消'
  }
  async offer(file: File) {
    if (this.job || this.disposed) return
    if (!fileName(file.name) || !Number.isSafeInteger(file.size)) {
      this.reset('文件名或大小无效')
      return
    }
    const job: Outgoing = {
      id: crypto.randomUUID(),
      name: file.name,
      file,
      size: file.size,
      state: 'reading',
      pos: 0,
      acked: 0,
    }
    this.show(job, '正在读取')
    this.progress.hidden = false
    try {
      const hash = sha256.create()
      const step = 1024 * 1024
      for (let pos = 0; pos < file.size; pos += step) {
        const chunk = await file.slice(pos, pos + step).arrayBuffer()
        if (this.job !== job) return
        hash.update(new Uint8Array(chunk))
        this.progress.value = (pos + chunk.byteLength) / file.size
        this.touch()
      }
      job.state = 'offered'
      this.progress.hidden = true
      this.progress.value = 0
      this.show(job, '等待对方接收')
      this.packet({ op: 'offer', name: job.name, size: job.size, sha: bytesToHex(hash.digest()) })
    } catch {
      if (this.job === job) this.reset('无法读取此文件')
    }
  }
  async accept() {
    const j = this.job
    if (j?.state !== 'invited') return
    j.state = 'opening'
    this.ok.hidden = true
    this.show(j, '正在准备接收')
    try {
      const spool = await FileSpool.open(j.size)
      if (this.job !== j) {
        spool.discard()
        return
      }
      this.progress.hidden = false
      this.show({ ...j, state: 'receiving', spool, hash: sha256.create(), pending: 0 }, '正在接收')
      this.packet({ op: 'accept' })
    } catch {
      if (this.job === j) this.abort('无法创建临时文件，请检查可用空间')
    }
  }
  async pump(j: Outgoing) {
    if (j.pumping) return
    j.pumping = true
    try {
      while (j.pos < j.size && j.pos - j.acked < windowSize * blockSize) {
        const start = j.pos
        const bytes = new Uint8Array(await j.file.slice(start, start + blockSize).arrayBuffer())
        if (this.job !== j) return
        if (bytes.length !== Math.min(blockSize, j.size - start)) throw Error()
        j.pos += bytes.length
        this.packet({ op: 'chunk', offset: start, data: btoa(String.fromCharCode(...bytes)) })
      }
      if (j.acked === j.size) {
        j.state = 'sent'
        this.packet({ op: 'end' })
      }
    } catch {
      if (this.job === j) this.abort('文件读取中断，请重新选择')
    } finally {
      j.pumping = false
    }
  }
  receive(m: FilePacket) {
    if (this.disposed || m.type !== 'file' || typeof m.id !== 'string' || !/^[a-f0-9-]{36}$/i.test(m.id)) return
    const j = this.job
    if (m.op === 'offer') {
      if (
        j ||
        !fileName(m.name) ||
        !Number.isSafeInteger(m.size) ||
        m.size < 0 ||
        typeof m.sha !== 'string' ||
        !/^[0-9a-f]{64}$/.test(m.sha)
      ) {
        this.send({ type: 'file', id: m.id, op: 'cancel' })
        return
      }
      this.show({ id: m.id, state: 'invited', name: m.name, size: m.size, sha: m.sha, pos: 0 }, '收到文件请求')
      this.ok.hidden = false
      this.cancel.textContent = '拒绝'
      return
    }
    if (!j || j.id !== m.id || ['reading', 'verified', 'saving'].includes(j.state)) return
    if (m.op === 'cancel') {
      this.reset('对方取消或拒绝了传输', 'info')
      return
    }
    this.touch()
    if (m.op === 'accept' && j.state === 'offered') {
      j.state = 'sending'
      this.show(j, '正在发送')
      this.progress.hidden = false
      this.pump(j)
    } else if (
      m.op === 'ack' &&
      j.state === 'sending' &&
      Number.isSafeInteger(m.offset) &&
      m.offset <= j.pos &&
      m.offset === Math.min(j.acked + blockSize, j.size)
    ) {
      j.acked = m.offset
      this.progress.value = j.acked / (j.size || 1)
      this.pump(j)
    } else if (
      m.op === 'chunk' &&
      j.state === 'receiving' &&
      j.pending < windowSize &&
      m.offset === j.pos &&
      typeof m.data === 'string' &&
      m.data.length <= 32768
    ) {
      try {
        const block = Uint8Array.from(atob(m.data), (c) => c.charCodeAt(0))
        if (!block.length || block.length !== Math.min(blockSize, j.size - j.pos)) throw Error()
        this.writeBlock(j, block)
      } catch {
        this.abort('文件块无效')
      }
    } else if (m.op === 'end' && j.state === 'receiving' && !j.pending && j.pos === j.size) {
      j.state = 'checking'
      this.verify(j)
    } else if (m.op === 'verified' && j.state === 'sent') this.reset('对方已接收并通过校验 · ' + j.name, 'success')
    else this.abort('文件传输次序异常')
  }
  // The file stream serializes writes. Only ACK a successful write, so a
  // slow disk cannot build up a queue larger than the protocol window.
  async writeBlock(j: Incoming, block: Uint8Array) {
    const end = j.pos + block.length
    j.pos = end
    j.pending++
    j.hash.update(block)
    try {
      await j.spool.writer.write(block)
      if (this.job !== j) return
      j.pending--
      this.progress.value = end / j.size
      this.packet({ op: 'ack', offset: end })
    } catch {
      if (this.job === j) this.abort('写入临时文件失败，请检查可用空间')
    }
  }
  async verify(j: Incoming) {
    if (bytesToHex(j.hash.digest()) !== j.sha) {
      this.abort('文件校验失败，已丢弃')
      return
    }
    try {
      await j.spool.finish()
      if (this.job !== j) return
      j.state = 'verified'
      clearTimeout(this.timer)
      this.progress.hidden = true
      this.save.hidden = false
      this.cancel.textContent = '丢弃'
      this.info.textContent = 'SHA-256 校验通过 · ' + j.name + ' · 仅保存可信文件'
      this.packet({ op: 'verified' })
    } catch {
      if (this.job === j) this.abort('临时文件保存失败，请检查可用空间')
    }
  }
  async download() {
    const j = this.job
    if (j?.state !== 'verified') return
    j.state = 'saving'
    this.save.hidden = true
    try {
      const saved = await j.spool.save(j.name)
      if (this.job !== j) return
      if (!saved) throw new DOMException('取消保存', 'AbortError')
      this.reset('已保存 · ' + j.name, 'success')
    } catch (error) {
      if (this.job !== j) return
      j.state = 'verified'
      this.save.hidden = false
      if (error instanceof DOMException && error.name === 'AbortError') message.info('已取消保存')
      else message.error('保存失败，请重试。')
    }
  }
}

export function setupHostTools() {
  let id = ''
  let ws: WebSocket | null = null
  let transfer: Transfer | null = null
  const root = $('host-tools')
  function clear() {
    transfer?.dispose()
    transfer = null
    root.hidden = true
  }
  const hostTools = (next?: string) => {
    next = next || ''
    if (id === next) return
    id = next
    ws?.close()
    ws = null
    clear()
    if (!id) return
    const url = stream('side/' + encodeURIComponent(id))
    const socket = (ws = new WebSocket(url))
    socket.onmessage = (event) => {
      if (ws !== socket) return
      const msg = JSON.parse(event.data)
      if (msg.type === 'share' && msg.files) {
        root.hidden = false
        transfer = new Transfer(root, (m) => {
          if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(m))
        })
      } else if (msg.type === 'file') transfer?.receive(msg)
    }
    socket.onclose = () => {
      if (socket === ws) {
        id = ''
        clear()
      }
    }
  }
  return hostTools
}
