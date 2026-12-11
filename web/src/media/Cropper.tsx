import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { errorText } from '../api/client'
import { media, mediaFile, type ImageEdit } from '../api/media'
import type { Media } from '../api/types'
import { Button, Field, IconButton, RadioGroup, Select, useToast } from '../ui'
import { ASPECTS, clampMove, dragCorner, fitAspect, isWhole, toPixels, turnedSize, type Corner, type Rect, type Turn } from './crop'

const SIZES = [0, 2560, 2048, 1600, 1200, 800]
const VIEW = 560

/** Crop, turn and shrink. The result is a new image; the original stays. */
export function Cropper({ image, onDone, onCancel }: { image: Media; onDone: (m: Media) => void; onCancel: () => void }) {
  const toast = useToast()
  const [turn, setTurn] = useState<Turn>(0)
  const [aspect, setAspect] = useState<(typeof ASPECTS)[number]['id']>('free')
  const [maxSide, setMaxSide] = useState(0)
  const [busy, setBusy] = useState(false)
  const bounds = turnedSize(image.width, image.height, turn)
  const [box, setBox] = useState<Rect>({ x: 0, y: 0, ...bounds })
  const scale = Math.min(VIEW / bounds.width, VIEW / bounds.height, 1)
  const drag = useRef<{ corner: Corner | 'move'; x: number; y: number; start: Rect } | null>(null)
  const ratio = ASPECTS.find((a) => a.id === aspect)!.ratio

  const rotate = (by: 90 | -90) => {
    const next = (((turn + by) % 360) + 360) % 360 as Turn
    const b = turnedSize(image.width, image.height, next)
    setTurn(next)
    setBox(fitAspect(ratio, b))
  }

  const start = (corner: Corner | 'move') => (e: PointerEvent) => {
    e.preventDefault()
    e.stopPropagation()
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    drag.current = { corner, x: e.clientX, y: e.clientY, start: box }
  }
  const move = (e: PointerEvent) => {
    const d = drag.current
    if (!d) return
    const dx = (e.clientX - d.x) / scale
    const dy = (e.clientY - d.y) / scale
    setBox(d.corner === 'move' ? clampMove({ ...d.start, x: d.start.x + dx, y: d.start.y + dy }, bounds) : dragCorner(d.start, d.corner, dx, dy, ratio, bounds))
  }
  const keys = (e: KeyboardEvent) => {
    const step = 10 / scale
    const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key]
    if (!d) return
    e.preventDefault()
    setBox(e.shiftKey ? dragCorner(box, 'se', d[0]!, d[1]!, ratio, bounds) : clampMove({ ...box, x: box.x + d[0]!, y: box.y + d[1]! }, bounds))
  }

  const save = async () => {
    const edit: ImageEdit = { rotate: turn }
    if (!isWhole(box, bounds)) edit.crop = toPixels(box, bounds)
    if (maxSide) edit.maxSide = maxSide
    setBusy(true)
    try {
      const made = await media.edit(image.id, edit)
      toast({ title: 'New image made', detail: 'The original is still in the library.' })
      onDone(made)
    } catch (err) {
      toast({ tone: 'danger', title: 'The image was not changed', detail: errorText(err) })
      setBusy(false)
    }
  }

  const out = toPixels(box, bounds)
  const shrink = maxSide && Math.max(out.width, out.height) > maxSide ? maxSide / Math.max(out.width, out.height) : 1
  const view = { width: bounds.width * scale, height: bounds.height * scale }
  const turned = turn === 90 || turn === 270
  return (
    <div className="grid gap-5 lg:grid-cols-[auto_16rem]">
      <div className="relative mx-auto touch-none select-none overflow-hidden bg-sunken" style={view} onPointerMove={move} onPointerUp={() => (drag.current = null)}>
        <img
          src={mediaFile(image.id, 'full')}
          alt=""
          draggable={false}
          className="absolute top-1/2 left-1/2 max-w-none"
          style={{
            width: (turned ? view.height : view.width) + 'px',
            height: (turned ? view.width : view.height) + 'px',
            transform: `translate(-50%, -50%) rotate(${turn}deg)`,
          }}
        />
        <div
          role="slider"
          tabIndex={0}
          aria-label="Crop area. Arrow keys move it; with Shift they change its size."
          aria-valuetext={`${out.width} by ${out.height} pixels, starting ${out.x} from the left and ${out.y} from the top`}
          onKeyDown={keys}
          onPointerDown={start('move')}
          className="absolute cursor-move border-2 border-white shadow-[0_0_0_9999px_rgb(0_0_0/0.5)] outline-offset-4"
          style={{ left: box.x * scale, top: box.y * scale, width: box.width * scale, height: box.height * scale }}
        >
          {(['nw', 'ne', 'sw', 'se'] as Corner[]).map((c) => (
            <span
              key={c}
              aria-hidden="true"
              onPointerDown={start(c)}
              className="absolute size-5 rounded-full border-2 border-accent bg-white"
              style={{ [c.includes('n') ? 'top' : 'bottom']: -10, [c.includes('w') ? 'left' : 'right']: -10, cursor: `${c}-resize` }}
            />
          ))}
        </div>
      </div>
      <div className="space-y-5">
        <div className="flex items-center gap-2">
          <span className="font-semibold">Turn</span>
          <IconButton icon="rotate-left" label="Turn left" onClick={() => rotate(-90)} />
          <IconButton icon="rotate-right" label="Turn right" onClick={() => rotate(90)} />
        </div>
        <RadioGroup
          inline
          legend="Shape"
          options={ASPECTS.map((a) => ({ value: a.id, label: a.label }))}
          value={aspect}
          onChange={(id) => {
            setAspect(id)
            setBox(fitAspect(ASPECTS.find((a) => a.id === id)!.ratio, bounds, id === 'free' ? undefined : box))
          }}
        />
        <Field label="Size" hint={`The new image will be ${Math.round(out.width * shrink)} × ${Math.round(out.height * shrink)} pixels.`}>
          <Select value={maxSide} onChange={(e) => setMaxSide(Number(e.target.value))}>
            {SIZES.map((s) => (
              <option key={s} value={s}>
                {s ? `At most ${s} pixels wide or high` : 'Keep the size'}
              </option>
            ))}
          </Select>
        </Field>
        <div className="flex flex-wrap gap-3">
          <Button onClick={onCancel}>Cancel</Button>
          <Button variant="primary" busy={busy} onClick={save}>
            Save as new image
          </Button>
        </div>
      </div>
    </div>
  )
}
