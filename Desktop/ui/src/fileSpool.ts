import { invoke } from './native'

// Queue writes in arrival order even when the Tauri worker pool is busy.
// The transfer protocol only allows four unacknowledged blocks.
export class FileSpool {
  private queue = Promise.resolve()
  private constructor(private id: number, private size: number) {}

  static async open(size: number) {
    return new FileSpool(await invoke<number>('spool_open'), size)
  }

  writer = {
    write: (chunk: Uint8Array) => {
      const packet = new Uint8Array(chunk.length + 4)
      new DataView(packet.buffer).setUint32(0, this.id, true)
      packet.set(chunk, 4)
      return this.queue = this.queue.then(() => invoke<void>('spool_write', packet))
    },
  }

  async finish() {
    await this.queue
    return invoke('spool_finish', { id: this.id, size: this.size })
  }

  save(name: string) {
    return invoke<boolean>('spool_save', { id: this.id, name })
  }

  discard() {
    return invoke('spool_drop', { id: this.id })
  }
}
