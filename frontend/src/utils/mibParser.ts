export type MibEntry = {
  name: string
  oid: string
  note: string
}

type Token = { kind: 'ident' | 'number' | 'string' | 'symbol'; value: string }
type Arc = { name?: string; number?: string }
type Definition = { name: string; macro: string; arcs: Arc[]; description: string }

const MAX_MIB_NOTE = 320

// Common SMI root nodes so MIBs that only import their parents still resolve.
const BUILTIN_OIDS: Record<string, string> = {
  ccitt: '0',
  'itu-t': '0',
  iso: '1',
  'joint-iso-ccitt': '2',
  'joint-iso-itu-t': '2',
  org: '1.3',
  dod: '1.3.6',
  internet: '1.3.6.1',
  directory: '1.3.6.1.1',
  mgmt: '1.3.6.1.2',
  'mib-2': '1.3.6.1.2.1',
  transmission: '1.3.6.1.2.1.10',
  experimental: '1.3.6.1.3',
  private: '1.3.6.1.4',
  enterprises: '1.3.6.1.4.1',
  security: '1.3.6.1.5',
  snmpv2: '1.3.6.1.6',
  snmpdomains: '1.3.6.1.6.1',
  snmpproxys: '1.3.6.1.6.2',
  snmpmodules: '1.3.6.1.6.3',
  zerodotzero: '0.0',
}

const OBJECT_MACROS = new Set([
  'OBJECT-TYPE',
  'OBJECT-IDENTITY',
  'MODULE-IDENTITY',
  'NOTIFICATION-TYPE',
  'OBJECT-GROUP',
  'NOTIFICATION-GROUP',
  'MODULE-COMPLIANCE',
  'AGENT-CAPABILITIES',
])

// Only regular managed objects become OID list entries; the rest are still
// indexed so symbolic parent chains can be resolved.
const EXPORTED_MACROS = new Set(['OBJECT-TYPE'])

function tokenize(text: string): Token[] {
  const tokens: Token[] = []
  let index = 0
  while (index < text.length) {
    const char = text[index]
    if (/\s/.test(char)) {
      index++
      continue
    }
    if (char === '-' && text[index + 1] === '-') {
      // ASN.1/SMI comment: "-- ..." until end of line (or closing "--").
      index += 2
      while (index < text.length && text[index] !== '\n') index++
      continue
    }
    if (char === '"') {
      index++
      let value = ''
      while (index < text.length) {
        if (text[index] === '"' && text[index + 1] === '"') {
          value += '"'
          index += 2
          continue
        }
        if (text[index] === '"') {
          index++
          break
        }
        value += text[index++]
      }
      tokens.push({ kind: 'string', value })
      continue
    }
    if (text.startsWith('::=', index)) {
      tokens.push({ kind: 'symbol', value: '::=' })
      index += 3
      continue
    }
    if (/[0-9]/.test(char)) {
      let value = ''
      while (index < text.length && /[0-9]/.test(text[index])) value += text[index++]
      tokens.push({ kind: 'number', value })
      continue
    }
    if (/[A-Za-z]/.test(char)) {
      let value = ''
      while (index < text.length && /[A-Za-z0-9_-]/.test(text[index])) value += text[index++]
      tokens.push({ kind: 'ident', value })
      continue
    }
    tokens.push({ kind: 'symbol', value: char })
    index++
  }
  return tokens
}

function macroAt(tokens: Token[], index: number): string | undefined {
  const token = tokens[index]
  if (token.kind !== 'ident') return undefined
  if (OBJECT_MACROS.has(token.value)) return token.value
  if (token.value === 'OBJECT' && tokens[index + 1]?.value === 'IDENTIFIER') return 'OBJECT IDENTIFIER'
  return undefined
}

function parseArcs(tokens: Token[], start: number): { arcs: Arc[]; next: number } {
  const arcs: Arc[] = []
  let index = start
  while (index < tokens.length && tokens[index].value !== '}') {
    const token = tokens[index]
    if (
      token.kind === 'ident' &&
      tokens[index + 1]?.value === '(' &&
      tokens[index + 2]?.kind === 'number' &&
      tokens[index + 3]?.value === ')'
    ) {
      arcs.push({ name: token.value, number: tokens[index + 2].value })
      index += 4
      continue
    }
    if (token.kind === 'number') arcs.push({ number: token.value })
    else if (token.kind === 'ident') arcs.push({ name: token.value })
    index++
  }
  return { arcs, next: index + 1 }
}

function descriptionBefore(tokens: Token[], macroIndex: number, assignIndex: number) {
  for (let index = macroIndex + 1; index < assignIndex; index++) {
    if (tokens[index].kind === 'ident' && tokens[index].value === 'DESCRIPTION') {
      const next = tokens[index + 1]
      if (next?.kind === 'string') return next.value
    }
  }
  return ''
}

function collectDefinitions(text: string, definitions: Map<string, Definition>) {
  const tokens = tokenize(text)
  for (let index = 0; index < tokens.length; index++) {
    const macro = macroAt(tokens, index)
    if (!macro) continue
    const nameToken = tokens[index - 1]
    if (!nameToken || nameToken.kind !== 'ident') continue
    const name = nameToken.value
    if (definitions.has(name)) continue
    let assign = index + 1
    while (assign < tokens.length && tokens[assign].value !== '::=') assign++
    if (assign >= tokens.length) continue
    if (tokens[assign + 1]?.value !== '{') continue
    const parsed = parseArcs(tokens, assign + 2)
    if (!parsed.arcs.length) continue
    definitions.set(name, { name, macro, arcs: parsed.arcs, description: descriptionBefore(tokens, index, assign) })
  }
}

function resolveOid(name: string, definitions: Map<string, Definition>, builtins: Map<string, string>, stack: Set<string>): string | undefined {
  const builtin = builtins.get(name.toLowerCase())
  if (builtin) return builtin
  if (stack.has(name)) return undefined
  const definition = definitions.get(name)
  if (!definition) return undefined
  stack.add(name)
  try {
    const first = definition.arcs[0]
    let base = ''
    let rest = definition.arcs
    if (first.name && first.number === undefined) {
      base = resolveOid(first.name, definitions, builtins, stack) ?? ''
      if (!base) return undefined
      rest = definition.arcs.slice(1)
    }
    const numbers: string[] = []
    for (const arc of rest) {
      if (!arc.number) return undefined
      numbers.push(arc.number)
    }
    if (!numbers.length) return base || undefined
    return base ? `${base}.${numbers.join('.')}` : numbers.join('.')
  } finally {
    stack.delete(name)
  }
}

function compareOid(left: string, right: string) {
  const a = left.split('.').map(Number)
  const b = right.split('.').map(Number)
  for (let index = 0; index < Math.max(a.length, b.length); index++) {
    const delta = (a[index] ?? -1) - (b[index] ?? -1)
    if (delta) return delta
  }
  return 0
}

function cleanNote(name: string, description: string) {
  const compact = description.replace(/\s+/g, ' ').trim()
  const note = compact ? `${name}: ${compact}` : name
  return note.length > MAX_MIB_NOTE ? `${note.slice(0, MAX_MIB_NOTE - 1)}…` : note
}

export function parseMibTexts(texts: string[]): MibEntry[] {
  const definitions = new Map<string, Definition>()
  for (const text of texts) collectDefinitions(text, definitions)
  const builtins = new Map(Object.entries(BUILTIN_OIDS))
  const byOid = new Map<string, MibEntry>()
  for (const definition of definitions.values()) {
    if (!EXPORTED_MACROS.has(definition.macro)) continue
    const oid = resolveOid(definition.name, definitions, builtins, new Set())
    if (!oid) continue
    const key = `.${oid}`
    const existing = byOid.get(key)
    if (existing) {
      if (!existing.note && definition.description) existing.note = cleanNote(definition.name, definition.description)
      continue
    }
    byOid.set(key, { name: definition.name, oid: key, note: cleanNote(definition.name, definition.description) })
  }
  return [...byOid.values()].sort((a, b) => compareOid(a.oid, b.oid))
}

export function parseMib(text: string): MibEntry[] {
  return parseMibTexts([text])
}

export function mibEntriesToOidRows(entries: MibEntry[], group = '') {
  return entries.map((entry) => ({ oid: entry.oid, note: entry.note, enabled: true, group }))
}
