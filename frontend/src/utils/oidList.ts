export type OidEntry = {
  oid: string
  note: string
  enabled: boolean
  group: string
}

export type OidParseResult = {
  entries: OidEntry[]
  skipped: number
}

const OID_PATTERN = /^\.?[0-9]+(?:\.[0-9]+)*$/
const FALSE_VALUES = new Set(['0', 'false', 'no', 'n', 'off', '否', '停用', '禁用'])
const TRUE_VALUES = new Set(['1', 'true', 'yes', 'y', 'on', '是', '启用'])
const HEADER_WORDS = new Set(['oid', 'oids', 'object identifier', 'objectidentifier', '对象标识符', '对象'])
const GROUP_HEADER_WORDS = new Set(['分组', '组', '厂商', 'group', 'vendor', 'category'])
const MAX_GROUP_LENGTH = 64

export function parseGroupName(value: unknown) {
  return typeof value === 'string' ? value.trim().slice(0, MAX_GROUP_LENGTH) : ''
}

export function isValidOid(value: string) {
  const oid = value.trim()
  return oid.length > 0 && oid.length <= 128 && OID_PATTERN.test(oid)
}

export function oidKey(value: string) {
  return value.trim().replace(/^\.+/, '')
}

function parseEnabled(value: string | undefined): boolean {
  const normalized = (value ?? '').trim().toLowerCase()
  if (!normalized) return true
  if (FALSE_VALUES.has(normalized)) return false
  if (TRUE_VALUES.has(normalized)) return true
  return true
}

function splitDelimitedLine(line: string): string[] {
  const delimiter = line.includes('\t') ? '\t' : ','
  const fields: string[] = []
  let current = ''
  let quoted = false
  for (let index = 0; index < line.length; index++) {
    const char = line[index]
    if (char === '"') {
      if (quoted && line[index + 1] === '"') {
        current += '"'
        index++
      } else {
        quoted = !quoted
      }
      continue
    }
    if (char === delimiter && !quoted) {
      fields.push(current.trim())
      current = ''
      continue
    }
    current += char
  }
  fields.push(current.trim())
  return fields
}

function looksLikeHeader(fields: string[]) {
  const first = (fields[0] ?? '').trim().toLowerCase()
  return HEADER_WORDS.has(first) || (first.includes('oid') && !isValidOid(first))
}

function normalizeRow(fields: string[], groupColumn: number): OidEntry | undefined {
  let oid = (fields[0] ?? '').trim()
  let note = (fields[1] ?? '').trim()
  const enabledValue = fields[2]
  const groupValue = groupColumn >= 0 && fields[groupColumn] !== undefined ? fields[groupColumn] : fields[3]
  const group = parseGroupName(groupValue)
  if (!fields.slice(1).some(Boolean) && /\s/.test(oid)) {
    // TXT-style "oid some remark" lines.
    const whitespace = oid.search(/\s/)
    note = oid.slice(whitespace).trim()
    oid = oid.slice(0, whitespace).trim()
  }
  if (!isValidOid(oid)) return undefined
  return { oid, note, enabled: parseEnabled(enabledValue), group }
}

export function parseOidRows(rows: string[][]): OidParseResult {
  const entries: OidEntry[] = []
  const seen = new Set<string>()
  let skipped = 0
  let first = true
  let groupColumn = 3
  for (const row of rows) {
    const fields = row.map((field) => String(field ?? '').trim())
    if (!fields.some(Boolean)) continue
    if (first) {
      first = false
      if (looksLikeHeader(fields)) {
        const detected = fields.findIndex((field) => GROUP_HEADER_WORDS.has(field.toLowerCase()))
        if (detected > 0) groupColumn = detected
        continue
      }
    }
    if (fields[0]?.startsWith('#')) continue
    const entry = normalizeRow(fields, groupColumn)
    if (!entry) {
      skipped++
      continue
    }
    const key = oidKey(entry.oid)
    if (seen.has(key)) continue
    seen.add(key)
    entries.push(entry)
  }
  return { entries, skipped }
}

export function parseOidText(text: string): OidParseResult {
  const rows = text
    .split(/\r?\n/)
    .filter((line) => line.trim() && !line.trim().startsWith('#'))
    .map(splitDelimitedLine)
  return parseOidRows(rows)
}

export function mergeOidEntries(existing: OidEntry[], incoming: OidEntry[]): OidEntry[] {
  const result = existing.map((entry) => ({ ...entry }))
  const index = new Map(result.map((entry, position) => [oidKey(entry.oid), position]))
  for (const item of incoming) {
    const oid = item.oid.trim()
    if (!isValidOid(oid)) continue
    const key = oidKey(oid)
    const position = index.get(key)
    const group = parseGroupName(item.group)
    if (position === undefined) {
      result.push({ oid, note: item.note.trim(), enabled: item.enabled !== false, group })
      index.set(key, result.length - 1)
    } else {
      if (!result[position].note && item.note.trim()) result[position].note = item.note.trim()
      if (!result[position].group && group) result[position].group = group
    }
  }
  return result
}

function quoteCsv(value: string) {
  const safe = /^[\t\r ]*[=+\-@]/.test(value) ? `'${value}` : value
  return `"${safe.replaceAll('"', '""')}"`
}

export function exportOidCSV(entries: OidEntry[]) {
  const rows = [
    ['OID', '备注', '启用', '分组'],
    ...entries.filter((entry) => isValidOid(entry.oid)).map((entry) => [entry.oid.trim(), entry.note.trim(), entry.enabled ? '是' : '否', entry.group.trim()]),
  ]
  return rows.map((row) => row.map(quoteCsv).join(',')).join('\r\n')
}

export function exportOidRows(entries: OidEntry[]) {
  return [
    ['OID', '备注', '启用', '分组'],
    ...entries.filter((entry) => isValidOid(entry.oid)).map((entry) => [entry.oid.trim(), entry.note.trim(), entry.enabled ? '是' : '否', entry.group.trim()]),
  ]
}
