// Shared entrypoint for the Windows WebView2 window and its encoding worker.
type Priming = { ready: boolean; codec?: VideoEncoder; limit?: number }
type Pixels = Uint8Array<ArrayBuffer>
;(() => {
  let socket: WebSocket | null = null
  let ready = false
  let retry: number | undefined
  let endpoint: string | undefined
  // Regulate the actual coded bytes, not just the requested bitrate.
  // A short window follows scrolling without pumping quality on every row.
  class RateControl {
    q = 35
    rate = 2000000
    count = 0
    bytes = 0
    target = 0
    choose(rate: number, fps: number, key: boolean) {
      const target = rate / (fps * 8)
      if (this.rate !== rate) {
        this.q += Math.round(6 * Math.log2(this.rate / rate))
        this.rate = rate
        this.count = this.bytes = 0
      }
      this.q = Math.min(46, Math.max(19, this.q))
      this.target = target
      return key ? Math.min(44, this.q + 3) : this.q
    }
    record(chunk: EncodedVideoChunk) {
      if (chunk.type === 'key') return
      this.bytes += chunk.byteLength
      if (++this.count < 10) return
      const ratio = this.bytes / (this.count * this.target)
      if (ratio > 1.09) this.q += ratio > 1.6 ? 3 : 1
      else if (ratio < 0.86) this.q -= ratio < 0.5 ? 2 : 1
      this.count = this.bytes = 0
    }
  }
  function connect() {
    if (!ready || socket || typeof VideoEncoder === 'undefined') return
    const url = new URL('encoder', endpoint)
    const ws = (socket = new WebSocket(url))
    ws.binaryType = 'arraybuffer'
    let encoder: VideoEncoder | null = null
    let signature: string | undefined
    let appliedRate: number | undefined
    let timestamp = 0,
      generation = 0
    let pending: ArrayBuffer | null = null
    let timer: number | undefined
    let previous: Pixels | null = null,
      spare: Pixels | null = null,
      active: Pixels | null = null
    let previousID: number | null = null,
      previousWidth = 0
    let fallback: HardwareAcceleration | null = null
    // The local bridge reuses identical scanlines from its last successful
    // encode. Never accept a patch for another connection or geometry.
    function pixels(buffer: ArrayBuffer, head: DataView, width: number, height: number) {
      const stride = width * 4,
        total = stride * height
      if (!head.getUint8(1)) {
        if (buffer.byteLength !== 16 + total) throw Error()
        return new Uint8Array(buffer, 16)
      }
      if (
        head.getUint8(1) !== 1 ||
        head.getUint32(16) !== previousID ||
        width !== previousWidth ||
        previous?.length !== total ||
        total > 16 * 1024 * 1024 ||
        buffer.byteLength < 20 + 2 * height
      )
        throw Error()
      const raw = spare?.length === total ? spare : new Uint8Array(total)
      const patch = new Uint8Array(buffer)
      let pos = 20 + height * 2
      for (let y = 0; y < height;) {
        const index = head.getUint16(20 + y * 2)
        const literal = index === 65535
        if (!literal && index & 0x8000) {
          const offset = (index & 0x7fff) * stride
          const left = head.getUint16(pos) * 4,
            size = head.getUint16(pos + 2) * 4
          pos += 4
          if (offset + stride > total || size === 0 || left + size > stride || pos + size > patch.length)
            throw Error()
          raw.set(previous.subarray(offset, offset + stride), y * stride)
          raw.set(patch.subarray(pos, pos + size), y * stride + left)
          pos += size
          y++
          continue
        }
        let run = 1
        while (
          y + run < height &&
          (literal || index + run < height) &&
          head.getUint16(20 + (y + run) * 2) === (literal ? 65535 : index + run)
        )
          run++
        const source = literal ? patch : previous
        const offset = literal ? pos : index * stride
        const end = offset + run * stride
        if (end > source.length) throw Error()
        raw.set(source.subarray(offset, end), y * stride)
        if (literal) pos = end
        y += run
      }
      if (pos !== patch.length) throw Error()
      return raw
    }
    // A cold GPU can take seconds to produce its first result. Keep
    // sending regular frames and try just ONE real frame in parallel.
    // That trial frame is never sent. Switch only on a fresh IDR.
    let priming: Priming | null = null
    let primaryGPU = false,
      requireKey = false
    let control: RateControl
    function discardTrial() {
      const entry = priming
      priming = null
      if (!entry) return
      clearTimeout(entry.limit)
      if (entry.codec?.state !== 'closed') entry.codec?.close()
    }
    function prime(
      config: VideoEncoderConfig,
      frame: VideoFrame,
      output: (chunk: EncodedVideoChunk) => void,
      fail: () => void,
    ) {
      const entry: Priming = { ready: false }
      priming = entry
      try {
        const gpu = (entry.codec = new VideoEncoder({
          output: (chunk) => {
            if (priming === entry) {
              clearTimeout(entry.limit)
              entry.ready = true
            } else if (encoder === gpu) output(chunk)
          },
          error: () => {
            if (priming === entry) discardTrial()
            else if (encoder === gpu) fail()
          },
        }))
        gpu.configure(config)
        entry.limit = setTimeout(() => {
          if (priming === entry) discardTrial()
        }, 8000)
        gpu.encode(frame, { keyFrame: true, avc: { quantizer: 36 } })
      } catch {
        discardTrial()
      }
    }
    const reset = () => {
      generation++
      discardTrial()
      primaryGPU = false
      clearTimeout(timer)
      if (encoder && encoder.state !== 'closed') encoder.close()
      encoder = null
      pending = null
      active = null
    }
    ws.onclose = () => {
      reset()
      previous = spare = null
      if (socket === ws) {
        socket = null
        if (ready) retry = setTimeout(connect, 2000)
      }
    }
    function encode(buffer: ArrayBuffer) {
      const head = new DataView(buffer)
      const width = head.getUint16(2),
        height = head.getUint16(4),
        framerate = head.getUint16(6),
        bitrate = head.getUint32(8)
      const next = [width, height, framerate].join(':')
      const configure = !encoder || signature !== next
      if (configure) {
        if (signature !== next) fallback = null
        signature = next
        reset()
      }
      const epoch = generation
      pending = buffer
      const fail = () => {
        if (epoch !== generation) return
        const current = pending
        // If the warmed GPU fails, return to the proven software path.
        // If software itself is unavailable, let the browser choose.
        const retryMode = primaryGPU || framerate <= 60 ? 'prefer-software' : 'no-preference'
        reset()
        if (!fallback && current && ws.readyState === WebSocket.OPEN) {
          fallback = retryMode
          encode(current)
        } else ws.close()
      }
      function output(chunk: EncodedVideoChunk) {
        if (epoch !== generation || !pending || !active || chunk.timestamp !== timestamp) return
        if (ws.readyState !== WebSocket.OPEN || chunk.byteLength > 1500000 || (requireKey && chunk.type !== 'key'))
          return fail()
        clearTimeout(timer)
        if (primaryGPU) control.record(chunk)
        const packet = new Uint8Array(4 + chunk.byteLength)
        previousID = new DataView(pending).getUint32(12)
        new DataView(packet.buffer).setUint32(0, previousID)
        if (active.length <= 16 * 1024 * 1024) {
          spare = previous
          previous = active
          previousWidth = new DataView(pending).getUint16(2)
        } else previous = spare = null
        active = null
        pending = null
        chunk.copyTo(packet.subarray(4))
        ws.send(packet)
      }
      try {
        const automatic = framerate > 60
        const switchNow = !!priming?.ready
        if (switchNow) {
          const hot = priming!.codec!
          priming = null
          const cold = encoder
          encoder = hot
          primaryGPU = true
          control = new RateControl()
          cold!.close()
        }
        // Reconfiguring bitrate must not force an IDR on every ACK.
        let trial: VideoEncoderConfig | undefined
        if (!primaryGPU && (configure || appliedRate !== bitrate)) {
          const blocks = Math.ceil(width / 16) * Math.ceil(height / 16)
          const level =
            blocks <= 3600 && framerate <= 30
              ? '1f'
              : blocks <= 8192 && framerate <= 30
                ? '28'
                : blocks <= 8704 && blocks * framerate <= 522240
                  ? '2a'
                  : blocks <= 8704 && blocks * framerate <= 589824
                    ? '32'
                    : '34'
          const common = { width, height, framerate, latencyMode: 'realtime', avc: { format: 'annexb' } } as const
          if (configure) {
            const instance = new VideoEncoder({
              output: (chunk) => {
                if (encoder === instance) output(chunk)
              },
              error: () => {
                if (encoder === instance) fail()
              },
            })
            encoder = instance
            if (automatic && !fallback)
              trial = {
                ...common,
                codec: 'avc1.4d00' + level,
                bitrateMode: 'quantizer',
                hardwareAcceleration: 'prefer-hardware',
              }
          }
          encoder!.configure({
            ...common,
            codec: 'avc1.4200' + level,
            bitrate,
            bitrateMode: 'variable',
            hardwareAcceleration: fallback || (automatic ? 'prefer-software' : 'no-preference'),
          })
          appliedRate = bitrate
        }
        timer = setTimeout(fail, 600)
        active = pixels(buffer, head, width, height)
        const duration = Math.round(1e6 / framerate)
        const frame = new VideoFrame(active, {
          format: 'BGRX',
          codedWidth: width,
          codedHeight: height,
          duration,
          timestamp: (timestamp += duration),
        })
        try {
          requireKey = configure || switchNow || !!head.getUint8(0)
          const options: VideoEncoderEncodeOptions = { keyFrame: requireKey }
          if (primaryGPU) options.avc = { quantizer: control.choose(bitrate, framerate, requireKey) }
          encoder!.encode(frame, options)
          if (trial) prime(trial, frame, output, fail)
        } finally {
          frame.close()
        }
      } catch {
        fail()
      }
    }
    ws.onmessage = (event) => {
      if (event.data === 'stop') {
        reset()
        fallback = null
        previous = spare = previousID = null
        return
      }
      encode(event.data)
    }
  }
  function enable(enabled: boolean) {
    if (ready === enabled) return
    ready = enabled
    clearTimeout(retry)
    if (enabled) connect()
    else {
      socket?.close()
      socket = null
    }
  }
  // Encoding must not share the UI/input/paint queue. Keep the encoder
  // socket in this same-origin worker; no raw pixels cross postMessage.
  if (typeof window === 'undefined') {
    if (typeof VideoEncoder === 'undefined') postMessage('fallback')
    else
      self.onmessage = (e) => {
        endpoint = e.data
        enable(true)
      }
    return
  }
  let worker: Worker | null = null
  window.encoderAvailable = (enabled, address) => {
    endpoint = address
    if (!enabled) {
      worker?.terminate()
      worker = null
      enable(false)
      return
    }
    if (worker || ready) return
    try {
      const instance = (worker = new Worker(new URL('encoder.js', location.href)))
      const fallback = () => {
        if (worker !== instance) return
        instance.terminate()
        worker = null
        enable(true)
      }
      instance.onmessage = (e) => {
        if (e.data === 'fallback') fallback()
      }
      instance.onerror = fallback
      instance.postMessage(address)
    } catch {
      enable(true)
    }
  }
  window.addEventListener('pagehide', () => window.encoderAvailable(false))
})()
