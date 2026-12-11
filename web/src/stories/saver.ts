import { ApiError, APP_STOPPED, errorText, type RequestOptions } from '../api/client'
import type { PostPatch } from '../api/stories'
import type { Post } from '../api/types'
import { differing, fieldsOf, onlyImagesMoved, withText, type Edits, type Fields, type FullPost } from './fields'
import { dropRescue, putRescue, rescueKey } from './rescue'

// Keeps one open story and the service in step. The rules, in order of importance:
//   1. Nothing the writer typed is ever dropped. An edit leaves `edits` only when the service has confirmed it.
//   2. One request at a time, each with the latest revision. Everything goes through `locked`.
//   3. The editor is never reloaded while it holds unsaved text or a word is being composed.
// It is a plain object, so it goes on saving after its screen has closed.

export const IDLE_MS = 1000
export const MAX_WAIT_MS = 10_000
const COMPOSING_MS = 250
const RETRY_MS = [2000, 4000, 8000, 15_000]
/** Browsers refuse more than 64 KiB for requests that outlive the page. */
const KEEPALIVE_BYTES = 60_000

export interface TextSource {
  /** Null when the editor cannot be read (gone or broken); the last text read is kept then. */
  getContent: () => string | null
  isComposing: () => boolean
}

export interface SaverApi {
  get: (id: string) => Promise<Post>
  save: (id: string, patch: PostPatch, options?: RequestOptions) => Promise<Post>
}

export type SaveState =
  | { kind: 'saved'; at: number }
  | { kind: 'saving' }
  /** `kept` is false when not even the emergency copy could be written. */
  | { kind: 'failed'; message: string; stopped: boolean; gone: boolean; kept: boolean }
  /** Changed here and in another window. `fields` are the ones that differ on both sides. */
  | { kind: 'clash'; latest: FullPost; fields: (keyof Fields)[] }

export interface StoryView {
  /** As the service has it. */
  post: FullPost
  /** With the changes made here. The text is missing the latest typing: ask the editor for it. */
  fields: Fields
  save: SaveState
  /** What the editor should show, and a number that rises when it must load it again. */
  load: { key: number; content: string }
}

const wait = (ms: number) => new Promise<void>((r) => setTimeout(r, ms))
const isStale = (err: unknown) => err instanceof ApiError && err.code === 'stale'

export class StorySaver {
  private post: FullPost
  private edits: Edits = {}
  /** The editor holds changes that are not in `edits` yet. */
  private textTouched = false
  private source: TextSource | null = null
  private view: StoryView
  private listeners = new Set<() => void>()
  private queue: Promise<unknown> = Promise.resolve()
  private active = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private rescueTimer: ReturnType<typeof setTimeout> | undefined
  private firstChangeAt = 0
  private failures = 0
  readonly rescueKey: string

  constructor(
    post: Post,
    private readonly api: SaverApi,
  ) {
    this.post = withText(post)
    this.rescueKey = rescueKey(post.id)
    this.view = {
      post: this.post,
      fields: fieldsOf(this.post),
      save: { kind: 'saved', at: Date.parse(post.updatedAt) },
      load: { key: 1, content: this.post.content },
    }
  }

  getView = () => this.view
  subscribe = (fn: () => void) => {
    this.listeners.add(fn)
    return () => void this.listeners.delete(fn)
  }
  private show(change: Partial<StoryView>) {
    this.view = { ...this.view, ...change }
    this.listeners.forEach((fn) => fn())
  }
  private showFields() {
    this.show({ post: this.post, fields: { ...fieldsOf(this.post), ...this.edits } })
  }

  get unsaved() {
    return this.textTouched || Object.keys(this.pending()).length > 0
  }
  private pending = () => differing(this.edits, fieldsOf(this.post))
  private composing = () => this.source?.isComposing() ?? false

  /** The text as it is on screen now. */
  currentText() {
    this.readEditor()
    return { title: this.edits.title ?? this.post.title, content: this.edits.content ?? this.post.content }
  }
  private readEditor() {
    if (!this.textTouched || !this.source) return
    let content: string | null = null
    try {
      content = this.source.getContent()
    } catch {
      // A broken editor must not cost the text read before.
    }
    if (content !== null) this.edits.content = content
    this.textTouched = false
  }

  get attached() {
    return this.source !== null
  }

  /** Connects the editor. Call the result before the editor goes away. */
  attach(source: TextSource): () => void {
    this.source = source
    this.listeners.forEach((fn) => fn())
    return () => {
      if (this.source !== source) return
      this.readEditor()
      this.source = null
      this.listeners.forEach((fn) => fn())
      // A screen that opens this story again starts with everything typed so far.
      this.show({ load: { key: this.view.load.key + 1, content: this.edits.content ?? this.post.content } })
      this.leave()
    }
  }

  change(edits: Edits) {
    this.edits = { ...this.edits, ...edits }
    this.showFields()
    this.touched()
  }

  textChanged() {
    this.textTouched = true
    this.touched()
  }

  private touched() {
    const { kind } = this.view.save
    if (kind === 'failed' || kind === 'clash') {
      this.rescueTimer ??= setTimeout(() => {
        this.rescueTimer = undefined
        if (this.unsaved) this.rescue()
      }, IDLE_MS)
      if (kind === 'clash' || this.timer) return // the next attempt is already planned
    }
    if (kind === 'saved') this.show({ save: { kind: 'saving' } })
    const now = Date.now()
    this.firstChangeAt ||= now
    this.plan(Math.max(0, Math.min(IDLE_MS, this.firstChangeAt + MAX_WAIT_MS - now)))
  }

  /** Stops planned saves, as closing the page would. Only for tests. */
  stop() {
    this.halted = true
    clearTimeout(this.timer)
    clearTimeout(this.rescueTimer)
  }
  private halted = false
  get isStopped() {
    return this.halted
  }

  private plan(ms: number) {
    clearTimeout(this.timer)
    if (this.halted) return
    this.timer = setTimeout(() => {
      this.timer = undefined
      if (this.composing()) this.plan(COMPOSING_MS)
      else void this.save()
    }, ms)
  }

  private locked<T>(work: () => Promise<T>): Promise<T> {
    const run = async () => {
      this.active++
      try {
        return await work()
      } finally {
        this.active--
      }
    }
    const result = this.queue.then(run, run)
    this.queue = result.catch(() => {})
    return result
  }

  /** Saves now what is unsaved. Resolves to false when something could not be saved. */
  save = (): Promise<boolean> => this.locked(() => this.send())

  /** Saves now and keeps the text in the history. */
  saveVersion = (): Promise<boolean> => this.locked(() => this.send('manual'))

  /** The page may be gone in a moment: keep a copy here first, then try to save. */
  leave() {
    this.readEditor()
    if (!this.unsaved) return
    this.rescue()
    if (this.halted || this.active || this.view.save.kind === 'clash') return
    void this.locked(() => this.send('autosave', true))
  }

  private async send(reason: 'autosave' | 'manual' = 'autosave', leaving = false): Promise<boolean> {
    if (this.view.save.kind === 'clash') return false
    while (!leaving && this.composing()) await wait(COMPOSING_MS)
    clearTimeout(this.timer)
    this.timer = undefined
    this.firstChangeAt = 0
    this.readEditor()
    const changed = this.pending()
    if (reason === 'autosave' && !Object.keys(changed).length) {
      this.settled()
      return true
    }
    if (this.view.save.kind === 'saved') this.show({ save: { kind: 'saving' } })
    const sent = reason === 'manual' ? { ...this.currentText(), ...changed } : changed
    try {
      await this.patch(sent, reason)
    } catch (err) {
      return isStale(err) ? this.merge(reason) : this.failed(err)
    }
    this.settled(Date.now())
    return true
  }

  /** Stores fields, and forgets the edits that are stored now. */
  private async patch(sent: Edits, reason: 'autosave' | 'manual') {
    const patch: PostPatch = { ...sent, revision: this.post.revision, reason }
    const keepalive = new TextEncoder().encode(JSON.stringify(patch)).length < KEEPALIVE_BYTES
    const saved = withText(await this.api.save(this.post.id, patch, { keepalive }))
    // The service may tidy a value, such as a space at the end. The writer's field must not jump because of that.
    this.post = { ...saved, ...fieldsOf(this.post), ...sent }
    this.edits = this.pending()
    this.showFields()
  }

  private settled(at?: number) {
    this.failures = 0
    if (this.unsaved) {
      // Typed during the request.
      this.show({ save: { kind: 'saving' } })
      if (!this.timer) this.touched()
      return
    }
    this.edits = {}
    clearTimeout(this.rescueTimer)
    this.rescueTimer = undefined
    dropRescue(this.rescueKey)
    const before = this.view.save
    if (at || before.kind !== 'saved') this.show({ save: { kind: 'saved', at: at ?? Date.parse(this.post.updatedAt) } })
  }

  private failed(err: unknown): false {
    const { code = 'internal', status = 500 } = err instanceof ApiError ? err : {}
    const stopped = code === APP_STOPPED
    const kept = this.rescue()
    this.show({ save: { kind: 'failed', message: errorText(err), stopped, gone: code === 'not_found', kept } })
    // Other refusals stay the same until the writer changes something.
    if (stopped || status >= 500 || status === 429) this.plan(RETRY_MS[Math.min(this.failures++, RETRY_MS.length - 1)]!)
    return false
  }

  private rescue(): boolean {
    this.readEditor()
    const { id: postId, profileId } = this.post
    const { title } = this.currentText()
    return putRescue({ key: this.rescueKey, postId, profileId, headline: title, at: new Date().toISOString(), fields: this.pending() })
  }

  /** Somebody else stored a newer revision. Joins both when they changed different things, else asks the writer. */
  private async merge(reason: 'autosave' | 'manual', attempt = 1): Promise<boolean> {
    let latest: FullPost
    try {
      latest = withText(await this.api.get(this.post.id))
      while (this.composing()) await wait(COMPOSING_MS)
    } catch (err) {
      return this.failed(err)
    }
    this.readEditor()
    const base = this.post
    const mine = this.pending()
    const fields = (Object.keys(differing(mine, latest)) as (keyof Fields)[]).filter(
      (k) => k in differing(latest, base) && !(k === 'content' && onlyImagesMoved(base.content, latest.content)),
    )
    if (fields.length) {
      this.show({ save: { kind: 'clash', latest, fields } })
      this.rescue()
      return false
    }
    this.take(latest, mine)
    const left = this.pending()
    if (Object.keys(left).length || reason === 'manual') {
      try {
        await this.patch(reason === 'manual' ? { ...this.currentText(), ...left } : left, reason)
      } catch (err) {
        return isStale(err) && attempt < 3 ? this.merge(reason, attempt + 1) : this.failed(err)
      }
    }
    this.settled(Date.now())
    return true
  }

  /** Moves to a newer revision, keeping `edits` on top of it. Reloads the editor if its text is not the writer's. */
  private take(latest: FullPost, edits: Edits) {
    const reload = edits.content === undefined && latest.content !== this.post.content
    this.post = latest
    this.edits = edits
    if (reload) this.show({ load: { key: this.view.load.key + 1, content: latest.content } })
    this.showFields()
  }

  private async receive(next: Post) {
    const latest = withText(next)
    if (latest.revision < this.post.revision) return
    while (latest.revision > this.post.revision && !this.unsaved && this.composing()) await wait(COMPOSING_MS)
    if (latest.revision > this.post.revision && !this.unsaved) {
      this.take(latest, {})
      this.show({ save: { kind: 'saved', at: Date.parse(latest.updatedAt) } })
      return
    }
    // Same text, or ours is newer. With a higher revision the next save finds out and joins both.
    this.post = { ...latest, ...fieldsOf(this.post), revision: this.post.revision }
    this.showFields()
  }

  /** Looks for changes made by the sync or in another window. Quiet when the service does not answer. */
  refresh = (): Promise<void> =>
    this.locked(async () => {
      try {
        await this.receive(await this.api.get(this.post.id))
      } catch (err) {
        if (err instanceof ApiError && err.code === 'not_found') this.failed(err)
      }
    })

  /**
   * Runs something that changes the story in the service, such as a submit, between two saves.
   * With `saveFirst` it includes everything typed so far, and fails if that cannot be saved.
   */
  act(work: (post: FullPost) => Promise<Post>, saveFirst: boolean): Promise<FullPost> {
    return this.locked(async () => {
      if (saveFirst && !(await this.send())) throw new Error('not saved')
      try {
        await this.receive(await work(this.post))
      } catch (err) {
        if (isStale(err)) await this.api.get(this.post.id).then((p) => this.receive(p)).catch(() => {})
        throw err
      }
      return this.post
    })
  }

  /** Puts older text in place of the present one, which goes to the history first. */
  replaceText(fields: Edits): Promise<boolean> {
    return this.locked(async () => {
      if (!(await this.send('manual'))) return false
      try {
        await this.patch(fields, 'manual')
      } catch (err) {
        if (!isStale(err)) return this.failed(err)
        await this.receive(await this.api.get(this.post.id))
        return false
      }
      this.reload()
      this.settled(Date.now())
      return true
    })
  }

  /** A manual save, which the service keeps in the history. */
  private keep = (fields: Edits) => this.patch(fields, 'manual')

  private reload() {
    this.show({ load: { key: this.view.load.key + 1, content: this.post.content } })
  }

  /** Settles a clash. The text that is not chosen goes to the history. */
  resolve(choice: 'mine' | 'theirs'): Promise<boolean> {
    return this.locked(async () => {
      const clash = this.view.save
      if (clash.kind !== 'clash') return true
      const mine = this.currentText()
      const edits = this.pending()
      const { title, content } = clash.latest
      const textDiffers = title !== mine.title || content !== mine.content
      this.show({ save: { kind: 'saving' } })
      this.post = clash.latest
      this.edits = edits
      try {
        if (textDiffers) await this.keep(choice === 'mine' ? { title, content } : mine)
        if (choice === 'theirs') {
          for (const k of clash.fields) delete this.edits[k]
          if (textDiffers) await this.keep({ title, content, ...this.edits })
          this.reload()
        }
        const left = this.pending()
        if (Object.keys(left).length) await this.patch(left, 'manual')
      } catch (err) {
        this.edits = { ...edits, ...this.edits }
        return isStale(err) ? this.merge('manual') : this.failed(err)
      }
      this.settled(Date.now())
      return true
    })
  }
}
