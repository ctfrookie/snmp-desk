export type PageSlice<T> = {
  items: T[]
  page: number
  pageCount: number
  pageSize: number
  start: number
  end: number
  total: number
}

export const MAX_PAGE_SIZE = 1000

export function normalizePageSize(value: number, fallback = 50) {
  if (!Number.isFinite(value)) return fallback
  return Math.min(Math.max(1, Math.floor(value)), MAX_PAGE_SIZE)
}

export function paginate<T>(all: T[], page: number, pageSize: number): PageSlice<T> {
  const size = normalizePageSize(pageSize)
  const total = all.length
  const pageCount = Math.max(1, Math.ceil(total / size))
  const current = Math.min(Math.max(1, Math.floor(Number.isFinite(page) ? page : 1)), pageCount)
  const start = (current - 1) * size
  const end = Math.min(start + size, total)
  return { items: all.slice(start, end), page: current, pageCount, pageSize: size, start, end, total }
}
