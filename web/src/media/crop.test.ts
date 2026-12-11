import { expect, it } from 'vitest'
import { clampMove, dragCorner, fitAspect, isWhole, toPixels, turnedSize } from './crop'

const pic = { width: 1600, height: 900 }

it('swaps sides when the picture is turned', () => {
  expect(turnedSize(1600, 900, 90)).toEqual({ width: 900, height: 1600 })
  expect(turnedSize(1600, 900, 180)).toEqual(pic)
})

it('fits a shape as large as possible', () => {
  expect(fitAspect(1, pic)).toEqual({ x: 350, y: 0, width: 900, height: 900 })
  expect(fitAspect(16 / 9, pic)).toEqual({ x: 0, y: 0, width: 1600, height: 900 })
  const tall = fitAspect(3 / 4, pic)
  expect(tall.height).toBe(900)
  expect(tall.width).toBe(675)
})

it('keeps the box inside the picture', () => {
  expect(clampMove({ x: -50, y: 800, width: 100, height: 200 }, pic)).toEqual({ x: 0, y: 700, width: 100, height: 200 })
})

it('drags a corner and keeps the shape', () => {
  const box = { x: 100, y: 100, width: 400, height: 300 }
  expect(dragCorner(box, 'se', 100, 0, 0, pic)).toEqual({ x: 100, y: 100, width: 500, height: 300 })
  const square = dragCorner(box, 'nw', -50, -10, 1, pic)
  expect(square.width).toBe(square.height)
  expect(square.x + square.width).toBe(500)
  expect(dragCorner(box, 'se', 5000, 5000, 0, pic)).toEqual({ x: 100, y: 100, width: 1500, height: 800 })
})

it('rounds to pixels inside the picture', () => {
  expect(toPixels({ x: 10.4, y: -0.2, width: 1590.7, height: 900.4 }, pic)).toEqual({ x: 10, y: 0, width: 1590, height: 900 })
  expect(isWhole({ x: 0, y: 0, ...pic }, pic)).toBe(true)
})
