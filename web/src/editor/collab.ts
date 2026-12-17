// The live document shared by everyone editing a page: a Yjs document, kept
// the same in every browser through the server's relay (internal/server/collab.go,
// which also describes the messages). The rich editor binds to it; what is
// typed anywhere appears everywhere, and cursors travel as awareness.
import * as Y from 'yjs'
import { Awareness, applyAwarenessUpdate, encodeAwarenessUpdate, removeAwarenessStates } from 'y-protocols/awareness'

const frameUpdate = 0
const frameAwareness = 1
const frameSnapshot = 2

export const closeLocked = 4423
export const closeGone = 4410

export interface Hello {
  /** Nobody has put the document in yet: load it from the text. */
  init: boolean
  /** You fold outside changes into the document. */
  leader: boolean
}

export interface CollabEvents {
  /** The server answered: whether to load the document, and whether you lead. */
  hello(h: Hello): void
  /** The document is here; editing can start. */
  synced(): void
  /** You became the one who folds outside changes in. */
  leader(): void
  /** Someone took the page alone; the connection is over. */
  locked(editor: { id: string; name: string }): void
  /** The draft was discarded; the connection is over. */
  gone(actor: string): void
  /** The connection dropped and is being opened again. */
  reconnecting(): void
}

type Listener<K extends keyof CollabEvents> = CollabEvents[K]

/** Someone holds the page alone. */
export class LockedByError extends Error {
  constructor(readonly editor: { id: string; name: string }) {
    super(`${editor.name} is editing this page alone`)
  }
}

export class CollabProvider {
  readonly doc = new Y.Doc()
  /**
   * Beside the content: `source`, the Markdown the content was last loaded
   * from, and `base`, the version that text is based on. Everyone writes back
   * the parts of `source` they did not touch, so it must be the same for all,
   * and it changes together with the content, in one transaction.
   */
  readonly meta: Y.Map<string>
  readonly awareness: Awareness
  /** The document has arrived (or was loaded here). */
  synced = false
  /** This browser folds outside changes into the document. */
  leader = false
  /** What the server first said, once it has. */
  hello: Hello | null = null
  /** Settles with the server's first word, or fails when someone holds the page alone. */
  readonly ready: Promise<Hello>
  private socket: WebSocket | null = null
  private listeners: Map<keyof CollabEvents, Set<(...args: never[]) => void>> = new Map()
  private closed = false
  private retries = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private hadHello = false

  constructor(
    private url: string,
    user: { name: string; color: string },
  ) {
    this.meta = this.doc.getMap('meta')
    this.awareness = new Awareness(this.doc)
    this.awareness.setLocalStateField('user', user)
    this.ready = new Promise((resolve, reject) => {
      this.on('hello', h => {
        this.hello = h
        resolve(h)
      })
      this.on('locked', editor => reject(new LockedByError(editor)))
      this.on('gone', () => reject(new Error('the draft was discarded')))
    })
    this.ready.catch(() => {}) // it is awaited where it matters
    this.doc.on('update', this.onDocUpdate)
    this.awareness.on('update', this.onAwarenessUpdate)
    window.addEventListener('beforeunload', this.unload)
  }

  on<K extends keyof CollabEvents>(event: K, fn: Listener<K>): () => void {
    let set = this.listeners.get(event)
    if (!set) this.listeners.set(event, (set = new Set()))
    set.add(fn as (...args: never[]) => void)
    return () => void set.delete(fn as (...args: never[]) => void)
  }
  private emit<K extends keyof CollabEvents>(event: K, ...args: Parameters<Listener<K>>) {
    for (const fn of this.listeners.get(event) ?? []) (fn as (...a: Parameters<Listener<K>>) => void)(...args)
  }

  /** The people here besides this one, from awareness. */
  peers(): { id: number; name: string; color: string }[] {
    const out: { id: number; name: string; color: string }[] = []
    for (const [id, state] of this.awareness.getStates()) {
      if (id === this.doc.clientID || !state.user) continue
      out.push({ id, name: String(state.user.name ?? ''), color: String(state.user.color ?? '') })
    }
    return out
  }

  connect() {
    if (this.closed) return
    const ws = new WebSocket(this.url)
    ws.binaryType = 'arraybuffer'
    this.socket = ws
    ws.onopen = () => {
      this.retries = 0
    }
    ws.onmessage = e => {
      if (typeof e.data === 'string') return this.onText(JSON.parse(e.data))
      const data = new Uint8Array(e.data as ArrayBuffer)
      const payload = data.subarray(1)
      if (data[0] === frameUpdate) Y.applyUpdate(this.doc, payload, this)
      else if (data[0] === frameAwareness) applyAwarenessUpdate(this.awareness, payload, this)
    }
    ws.onclose = e => {
      if (this.socket !== ws) return
      this.socket = null
      if (this.closed || e.code === closeLocked || e.code === closeGone) return
      this.retries++
      this.emit('reconnecting')
      this.timer = setTimeout(() => this.connect(), Math.min(1000 * 2 ** this.retries, 10_000))
    }
  }

  private onText(msg: { type: string; [k: string]: unknown }) {
    switch (msg.type) {
      case 'hello': {
        const h: Hello = { init: !!msg.init, leader: !!msg.leader }
        this.leader = h.leader
        if (this.hadHello || this.hasContent()) {
          // Back after a drop (or the server forgot the room): what is here is the
          // document, or part of it. Give it to the room and take what the room has.
          this.send(frameUpdate, Y.encodeStateAsUpdate(this.doc))
          if (h.init) this.markSynced()
        } else {
          this.hadHello = true
          this.emit('hello', h)
        }
        if (this.awareness.getLocalState()) this.send(frameAwareness, encodeAwarenessUpdate(this.awareness, [this.doc.clientID]))
        break
      }
      case 'synced':
        this.markSynced()
        break
      case 'init':
        // The one who was loading the document left before it arrived.
        if (!this.hasContent()) this.emit('hello', { init: true, leader: this.leader })
        break
      case 'leader':
        this.leader = true
        this.emit('leader')
        break
      case 'compact':
        this.send(frameSnapshot, Y.encodeStateAsUpdate(this.doc))
        break
      case 'locked':
        this.closed = true
        this.emit('locked', msg.editor as { id: string; name: string })
        break
      case 'gone':
        this.closed = true
        this.emit('gone', String(msg.actor ?? ''))
        break
    }
  }

  private hasContent() {
    return this.doc.getXmlFragment('default').length > 0
  }

  /** Runs `fn`, which puts text into the content, as one change together with the text itself and its base. */
  loadFrom(source: string, base: string, fn: () => void) {
    this.doc.transact(() => {
      fn()
      this.meta.set('source', source)
      this.meta.set('base', base)
    })
  }

  /** Called by the one who loads the document from text: the room now has it. */
  markSynced() {
    if (this.synced) return
    this.synced = true
    this.emit('synced')
  }

  private onDocUpdate = (update: Uint8Array, origin: unknown) => {
    if (origin !== this) this.send(frameUpdate, update)
  }
  private onAwarenessUpdate = ({ added, updated, removed }: { added: number[]; updated: number[]; removed: number[] }, origin: unknown) => {
    if (origin === this) return
    this.send(frameAwareness, encodeAwarenessUpdate(this.awareness, [...added, ...updated, ...removed]))
  }

  private send(kind: number, payload: Uint8Array) {
    if (this.socket?.readyState !== WebSocket.OPEN) return
    const frame = new Uint8Array(1 + payload.length)
    frame[0] = kind
    frame.set(payload, 1)
    this.socket.send(frame)
  }

  /** Takes the page alone: the room forgets the document and the others are sent away. */
  reset() {
    if (this.socket?.readyState === WebSocket.OPEN) this.socket.send(JSON.stringify({ type: 'reset' }))
    this.destroy()
  }

  private unload = () => {
    removeAwarenessStates(this.awareness, [this.doc.clientID], 'unload')
  }

  destroy() {
    this.closed = true
    clearTimeout(this.timer)
    window.removeEventListener('beforeunload', this.unload)
    removeAwarenessStates(this.awareness, [this.doc.clientID], 'destroy')
    this.awareness.destroy()
    this.doc.off('update', this.onDocUpdate)
    const ws = this.socket
    this.socket = null
    ws?.close()
    this.doc.destroy()
  }
}

