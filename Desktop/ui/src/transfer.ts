import { message } from '@ui'
import { stream } from './native'
import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'
import { $, elements } from './dom'
import { FileSpool } from './fileSpool'
import { fileSize } from '../../../Shared/fileSize'

const blockSize = 24 * 1024,
  windowSize = 4,
  readSize = blockSize * 8

// Native codecs avoid allocating a string and iterating over every byte on
// the drawing thread. Older system WebViews still use the same wire format.
function encodeBlock(bytes: Uint8Array): string {
  if ('toBase64' in bytes && typeof bytes.toBase64 === 'function') return bytes.toBase64()
  return btoa(Reflect.apply(String.fromCharCode, null, bytes))
}

function decodeBlock(text: string): Uint8Array {
  if ('fromBase64' in Uint8Array && typeof Uint8Array.fromBase64 === 'function') return Uint8Array.fromBase64(text)
  const raw = atob(text)
  const bytes = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
  return bytes
}

// Match Session/files.go. ACK spacing reflects congestion without penalizing
// a fast link just because the computer is far away.
class FileWindow {
  limit = 2
  private acks = 0
  private start = 0

  acknowledge() {
    const now = performance.now()
    this.acks++
    if (this.limit === 1) {
      if (this.acks >= 32 || now - this.start >= 6000) {
        this.limit = 2
        this.acks = 0
      }
      return
    }
    if (this.acks === 1) this.start = now
    if (this.acks < this.limit) return
    const gap = (now - this.start) / (this.acks - 1)
    this.acks = 0
    this.limit = gap >= 80 ? 1 : gap <= 40 ? windowSize : 2
    if (this.limit === 1) this.start = now
  }
}

type FileMeta = { name: string; size: number; sha: string }
export type FilePacket = { type: 'file'; id: string } & FileMessage
type FileMessage =
  | ({ op: 'offer' } & FileMeta)
  | { op: 'chunk'; offset: number; data: string }
  | { op: 'ack' | 'saving'; offset: number }
  | { op: 'end'; trackSave?: boolean }
  | { op: 'accept' | 'verified' | 'cancel' }
type Job = { id: string; name: string; size: number; pos: number }
type Outgoing = Job & {
  file: File
  buffered: Uint8Array
  state: 'reading' | 'offered' | 'sending' | 'sent'
  acked: number
  saved?: number
  window: FileWindow
  pumping?: boolean
}
type Invitation = Job & FileMeta & { state: 'opening' }
type Incoming = Job &
  FileMeta & {
    state: 'receiving' | 'checking'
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
  private readonly percent: HTMLElement
  private nextPaint = 0
  private readonly picker: HTMLInputElement
  private readonly pick: HTMLButtonElement
  private readonly cancel: HTMLButtonElement

  constructor(parent: HTMLElement, send: (packet: FilePacket) => void) {
    this.send = send
    this.root = $<HTMLTemplateElement>('file-template').content.firstElementChild!.cloneNode(true) as HTMLElement
    parent.append(this.root)
    const find = elements(this.root)
    this.info = find('p')
    this.progress = find('progress')
    this.percent = find('.file-percent')
    this.picker = find('input')
    this.pick = find('.choose')
    this.cancel = find('.reject')
    this.pick.onclick = () => this.picker.click()
    this.picker.onchange = () => {
      const file = this.picker.files?.[0]
      this.picker.value = ''
      if (file) this.offer(file)
    }
    this.cancel.onclick = () => {
      if (this.job?.state === 'sent') this.reset('已停止等待，请在对方设备确认保存结果。', 'info')
      else this.abort('传输已取消', 'info')
    }
  }
  reset(text = '', type: 'success' | 'error' | 'info' = 'error') {
    clearTimeout(this.timer)
    if (this.job && 'spool' in this.job) void this.job.spool.discard()
    this.job = null
    this.info.textContent = ''
    if (text) message[type](text)
    this.pick.disabled = false
    this.cancel.hidden = this.progress.hidden = true
    this.progress.value = 0
  }
  dispose(interrupted = false) {
    if (interrupted && this.job) message.warning('文件传输中断，请确认接收结果。')
    this.reset()
    this.root.remove()
    this.disposed = true
  }
  abort(text: string, type: 'error' | 'info' = 'error') {
    if (this.job && this.job.state !== 'reading') this.packet({ op: 'cancel' })
    this.reset(text, type)
  }
  packet(message: FileMessage) {
    if (this.job) this.send({ type: 'file', id: this.job.id, ...message })
  }
  touch() {
    clearTimeout(this.timer)
    this.timer = setTimeout(() => {
      if (this.job?.state === 'sent') this.reset('未收到保存结果，请在对方设备确认。', 'info')
      else this.abort('文件传输已超时')
    }, 60000)
  }
  show(job: TransferJob, message: string) {
    this.job = job
    if (job.state === 'checking') clearTimeout(this.timer)
    else this.touch()
    this.info.textContent = message + ' · ' + job.name + ' · ' + fileSize(job.size)
    this.progress.hidden = !['reading', 'sending', 'receiving'].includes(job.state)
    this.nextPaint = 0
    this.progress.value = 0
    this.percent.textContent = '0%'
    this.pick.disabled = true
    this.cancel.hidden = job.state === 'checking'
    this.cancel.textContent = job.state === 'sent' ? '停止等待' : '取消'
  }
  // Keep acknowledgements immediate. Only repaint the visible percentage
  // when it changes, at most five times per second while streaming.
  private advance(done: number, size: number) {
    const value = Math.floor(100 * done / size)
    if (value === this.progress.value || (value < 100 && performance.now() < this.nextPaint)) return
    this.nextPaint = performance.now() + 200
    this.progress.value = value
    this.percent.textContent = value + '%'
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
      buffered: new Uint8Array(),
      size: file.size,
      state: 'reading',
      pos: 0,
      acked: 0,
      window: new FileWindow(),
    }
    this.show(job, '正在读取')
    try {
      const hash = sha256.create()
      const step = 1024 * 1024
      for (let pos = 0; pos < file.size; pos += step) {
        const chunk = await file.slice(pos, pos + step).arrayBuffer()
        if (this.job !== job) return
        hash.update(new Uint8Array(chunk))
        this.advance(pos + chunk.byteLength, file.size)
        this.touch()
      }
      job.state = 'offered'
      this.show(job, '正在准备传输')
      this.packet({ op: 'offer', name: job.name, size: job.size, sha: bytesToHex(hash.digest()) })
    } catch {
      if (this.job === job) this.reset('无法读取此文件')
    }
  }
  private async accept(j: Invitation) {
    this.show(j, '正在准备接收')
    try {
      const spool = await FileSpool.open(j.size)
      if (this.job !== j) {
        spool.discard()
        return
      }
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
      while (j.pos < j.size && j.pos - j.acked < j.window.limit * blockSize) {
        const start = j.pos
        if (!j.buffered.length) {
          // Read ahead locally, never enlarge the network window.
          const data = await j.file.slice(start, start + readSize).arrayBuffer()
          if (this.job !== j) return
          if (data.byteLength !== Math.min(readSize, j.size - start)) throw Error()
          j.buffered = new Uint8Array(data)
          // An ACK can shrink the window while a disk read is in progress.
          if (j.pos - j.acked >= j.window.limit * blockSize) break
        }
        const bytes = j.buffered.subarray(0, blockSize)
        j.buffered = j.buffered.subarray(bytes.length)
        j.pos += bytes.length
        this.packet({ op: 'chunk', offset: start, data: encodeBlock(bytes) })
      }
      if (j.acked === j.size) {
        j.state = 'sent'
        this.show(j, '等待接收确认')
        this.packet({ op: 'end', trackSave: true })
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
      void this.accept({ id: m.id, state: 'opening', name: m.name, size: m.size, sha: m.sha, pos: 0 })
      return
    }
    if (!j || j.id !== m.id || j.state === 'reading' || j.state === 'checking') return
    if (m.op === 'cancel') {
      this.reset('对方已取消传输', 'info')
      return
    }
    if (m.op === 'saving') {
      // The payload has arrived, but publication may still fail. Ignore
      // duplicates: a stalled copy must still time out.
      if (j.state !== 'sent' || !Number.isSafeInteger(m.offset) || m.offset <= (j.saved ?? 0) || m.offset >= j.size) return
      if (!j.saved) {
        this.show(j, '对方正在保存')
        this.progress.hidden = false
      } else this.touch()
      j.saved = m.offset
      this.advance(m.offset, j.size)
      return
    }
    this.touch()
    if (m.op === 'accept' && j.state === 'offered') {
      j.state = 'sending'
      this.show(j, '正在发送')
      this.pump(j)
    } else if (
      m.op === 'ack' &&
      j.state === 'sending' &&
      Number.isSafeInteger(m.offset) &&
      m.offset <= j.pos &&
      m.offset === Math.min(j.acked + blockSize, j.size)
    ) {
      j.acked = m.offset
      j.window.acknowledge()
      this.advance(j.acked, j.size)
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
        const block = decodeBlock(m.data)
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
      this.advance(end, j.size)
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
    this.show(j, '正在保存')
    try {
      const name = await j.spool.finish(j.name)
      if (this.job !== j) return
      this.packet({ op: 'verified' })
      this.reset('已保存至下载 / Open Desktop / ' + name, 'success')
    } catch {
      if (this.job === j) this.abort('文件保存失败，请检查下载目录和可用空间')
    }
  }
}

export function setupHostTools() {
  let id = ''
  let ws: WebSocket | null = null
  let retry: number | undefined
  let attempts = 0
  let transfer: Transfer | null = null
  const root = $('host-tools')
  function clear(interrupted = false) {
    transfer?.dispose(interrupted)
    transfer = null
    root.hidden = true
  }
  function connect() {
    if (!id) return
    const url = stream('side/' + encodeURIComponent(id))
    const socket = (ws = new WebSocket(url))
    socket.onmessage = (event) => {
      if (ws !== socket) return
      const msg = JSON.parse(event.data)
      if (msg.type === 'share' && msg.files) {
        attempts = 0
        root.hidden = false
        transfer = new Transfer(root, (m) => {
          if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(m))
        })
      } else if (msg.type === 'file') transfer?.receive(msg)
    }
    socket.onclose = () => {
      if (socket !== ws) return
      ws = null
      clear(true)
      // A dropped local socket need not end the remote session. Reopen
      // only its file panel, never replay a document or an interrupted job.
      if (attempts < 3) retry = setTimeout(connect, 500 * 3 ** attempts++)
    }
  }
  return (next = '') => {
    if (next === id) return
    clearTimeout(retry)
    attempts = 0
    id = next
    ws?.close()
    ws = null
    clear()
    connect()
  }
}
