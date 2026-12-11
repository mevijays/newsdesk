export interface Rect {
  x: number
  y: number
  width: number
  height: number
}
export type Turn = 0 | 90 | 180 | 270
export type Corner = 'nw' | 'ne' | 'sw' | 'se'

export const ASPECTS = [
  { id: 'free', label: 'Free', ratio: 0 },
  { id: '16:9', label: '16:9', ratio: 16 / 9 },
  { id: '4:3', label: '4:3', ratio: 4 / 3 },
  { id: '1:1', label: 'Square', ratio: 1 },
  { id: '3:4', label: '3:4', ratio: 3 / 4 },
] as const

const MIN = 16

export const turnedSize = (width: number, height: number, turn: Turn) =>
  turn === 90 || turn === 270 ? { width: height, height: width } : { width, height }

/** The largest rectangle of this shape inside the picture, centred on `around`. */
export function fitAspect(ratio: number, bounds: { width: number; height: number }, around?: Rect): Rect {
  if (!ratio) return around ?? { x: 0, y: 0, ...bounds }
  let width = bounds.width
  let height = width / ratio
  if (height > bounds.height) {
    height = bounds.height
    width = height * ratio
  }
  const cx = around ? around.x + around.width / 2 : bounds.width / 2
  const cy = around ? around.y + around.height / 2 : bounds.height / 2
  return clampMove({ x: cx - width / 2, y: cy - height / 2, width, height }, bounds)
}

export function clampMove(r: Rect, bounds: { width: number; height: number }): Rect {
  return {
    ...r,
    x: Math.min(Math.max(0, r.x), bounds.width - r.width),
    y: Math.min(Math.max(0, r.y), bounds.height - r.height),
  }
}

/** Drags one corner, keeping the opposite corner in place and the shape when `ratio` is set. */
export function dragCorner(r: Rect, corner: Corner, dx: number, dy: number, ratio: number, bounds: { width: number; height: number }): Rect {
  const left = corner.includes('w')
  const top = corner.includes('n')
  const fixedX = left ? r.x + r.width : r.x
  const fixedY = top ? r.y + r.height : r.y
  const room = { w: left ? fixedX : bounds.width - fixedX, h: top ? fixedY : bounds.height - fixedY }
  let width = Math.min(Math.max(MIN, r.width + (left ? -dx : dx)), room.w)
  let height = Math.min(Math.max(MIN, r.height + (top ? -dy : dy)), room.h)
  if (ratio) {
    if (width / height > ratio) width = height * ratio
    else height = width / ratio
  }
  return { x: left ? fixedX - width : fixedX, y: top ? fixedY - height : fixedY, width, height }
}

/** Whole pixels inside the picture, as the service expects them. */
export function toPixels(r: Rect, bounds: { width: number; height: number }): Rect {
  const x = Math.max(0, Math.round(r.x))
  const y = Math.max(0, Math.round(r.y))
  return { x, y, width: Math.min(bounds.width - x, Math.round(r.width)), height: Math.min(bounds.height - y, Math.round(r.height)) }
}

export const isWhole = (r: Rect, bounds: { width: number; height: number }) =>
  r.x <= 0.5 && r.y <= 0.5 && Math.abs(r.width - bounds.width) <= 1 && Math.abs(r.height - bounds.height) <= 1
