import { describe, expect, it } from 'vitest'
import { normalizePageSize, paginate } from './pagination'

const rows = Array.from({ length: 123 }, (_, index) => index + 1)

describe('paginate', () => {
  it('slices a page and reports the visible range', () => {
    const page = paginate(rows, 2, 50)
    expect(page.page).toBe(2)
    expect(page.pageCount).toBe(3)
    expect(page.items[0]).toBe(51)
    expect(page.items).toHaveLength(50)
    expect(page.start).toBe(50)
    expect(page.end).toBe(100)
    expect(page.total).toBe(123)
  })

  it('clamps an out-of-range page to the last page', () => {
    const page = paginate(rows, 99, 10)
    expect(page.page).toBe(13)
    expect(page.items).toEqual([121, 122, 123])
    expect(page.end).toBe(123)
  })

  it('supports empty data and normalizes page sizes', () => {
    const page = paginate([], 4, 10)
    expect(page.page).toBe(1)
    expect(page.pageCount).toBe(1)
    expect(page.items).toEqual([])
    expect(normalizePageSize(0)).toBe(1)
    expect(normalizePageSize(12.9)).toBe(12)
    expect(normalizePageSize(Number.NaN)).toBe(50)
    expect(normalizePageSize(99999)).toBe(1000)
  })
})
