export type ExportResult = {
  target: string
  host?: string
  port?: number
  version: string
  operation: string
  oid: string
  type?: string
  value?: string
  status: string
  error?: string
  elapsedMs: number
  time: string
}

function quoteCsv(value: string | number | undefined) {
  const raw = String(value ?? '')
  const safe = /^[\t\r ]*[=+\-@]/.test(raw) ? `'${raw}` : raw
  return `"${safe.replaceAll('"', '""')}"`
}

function compareOID(left: string, right: string) {
  const a = left.replace(/^\./, '').split('.').map(Number)
  const b = right.replace(/^\./, '').split('.').map(Number)
  for (let index = 0; index < Math.max(a.length, b.length); index++) {
    const delta = (a[index] ?? -1) - (b[index] ?? -1)
    if (delta) return delta
  }
  return 0
}

function resultOids(oid: string) {
  return [...new Set(oid.split(',').map((part) => part.trim()).filter(Boolean))]
}

function addressColumns(result: ExportResult): [string, string | number] {
  if (result.host) return [result.host, result.port ?? '']
  const ipv6 = result.target.match(/^\[(.+)]:(\d+)$/)
  if (ipv6) return [ipv6[1], Number(ipv6[2])]
  const separator = result.target.lastIndexOf(':')
  if (separator >= 0 && /^\d+$/.test(result.target.slice(separator + 1))) {
    return [result.target.slice(0, separator), Number(result.target.slice(separator + 1))]
  }
  return [result.target, '']
}

export function groupedResultsCSV(results: ExportResult[]) {
  return groupedResultsRows(results).map((row) => row.map(quoteCsv).join(',')).join('\r\n')
}

export function groupedResultsRows(results: ExportResult[]): Array<Array<string | number>> {
  const groups = new Map<string, ExportResult[]>()
  for (const result of results) {
    const key = [result.target, result.version, result.operation].join('\u0000')
    const group = groups.get(key)
    if (group) group.push(result)
    else groups.set(key, [result])
  }

  const isWalk = results.some((result) => result.operation === 'walk')
  if (isWalk) {
    const header = ['目标设备', '端口', '版本', '操作', 'OID', '类型', '值', '状态', '错误', '耗时(ms)', '时间']
    const rows = results.map((row) => [...addressColumns(row), row.version, row.operation, row.oid, row.type ?? '', row.value ?? '', row.status, row.error ?? '', row.elapsedMs, row.time])
    return [header, ...rows]
  }

  const oids = [...new Set(results.flatMap((result) => resultOids(result.oid)))].sort(compareOID)
  const header = ['目标设备', '端口', 'SNMP 版本', '操作', '耗时总计(ms)', '时间', ...oids.map((oid) => `OID ${oid}`)]
  const rows = [...groups.values()].map((group) => {
    const first = group[0]
    const byOID = new Map<string, ExportResult>()
    for (const result of group) {
      const keys = resultOids(result.oid)
      if (keys.length === 1) {
        byOID.set(keys[0], result)
        continue
      }
      for (const key of keys) {
        if (!byOID.has(key)) byOID.set(key, result)
      }
    }
    const elapsed = group.reduce((sum, result) => sum + result.elapsedMs, 0)
    const time = group.reduce((latest, result) => result.time > latest ? result.time : latest, '')
    const values = oids.map((oid) => {
      const result = byOID.get(oid)
      if (!result) return ''
      if (result.status !== 'success') return `错误: ${result.error ?? '未知错误'}`
      return result.value ?? ''
    })
    return [...addressColumns(first), first.version, first.operation, elapsed, time, ...values]
  })
  return [header, ...rows]
}
