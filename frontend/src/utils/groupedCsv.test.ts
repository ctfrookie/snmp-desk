import { describe, expect, it } from 'vitest'
import { groupedResultsCSV } from './groupedCsv'

describe('groupedResultsCSV', () => {
  it('exports multiple OIDs from the same target on one row', () => {
    const csv = groupedResultsCSV([
      { target: '192.0.2.1:161', version: '2c', operation: 'get', oid: '.1.3.6.1.2', type: 'Integer', value: '9', status: 'success', elapsedMs: 3, time: '2026-01-01T00:00:02Z' },
      { target: '192.0.2.1:161', version: '2c', operation: 'get', oid: '.1.3.6.1.1', type: 'OctetString', value: 'device', status: 'success', elapsedMs: 4, time: '2026-01-01T00:00:01Z' },
    ])
    const lines = csv.split('\r\n')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toContain('OID .1.3.6.1.1')
    expect(lines[0]).toContain('"目标设备","端口"')
    expect(lines[1]).toContain('"192.0.2.1","161"')
    expect(lines[1]).toContain('"device"')
    expect(lines[1]).toContain('"9"')
    expect(lines[1]).not.toContain('OctetString:')
  })

  it('splits comma-joined OIDs from failed batches into separate columns', () => {
    const csv = groupedResultsCSV([
      { target: '192.0.2.1:161', version: '2c', operation: 'get', oid: '.1.3.6.1.2.1.1.1.0', type: 'OctetString', value: 'device', status: 'success', elapsedMs: 4, time: '2026-01-01T00:00:01Z' },
      { target: '192.0.2.1:161', version: '2c', operation: 'get', oid: '.1.3.6.1.2.1.1.5.0', type: 'OctetString', value: 'router', status: 'success', elapsedMs: 4, time: '2026-01-01T00:00:01Z' },
      { target: '192.0.2.2:161', version: '2c', operation: 'get', oid: '.1.3.6.1.2.1.1.1.0, .1.3.6.1.2.1.1.5.0', status: 'error', error: '请求超时', elapsedMs: 2000, time: '2026-01-01T00:00:02Z' },
    ])
    const [header, ...rows] = csv.split('\r\n')
    expect(header).toContain('"OID .1.3.6.1.2.1.1.1.0"')
    expect(header).toContain('"OID .1.3.6.1.2.1.1.5.0"')
    expect(header).not.toContain('.1.3.6.1.2.1.1.1.0, .1.3.6.1.2.1.1.5.0')
    const failedRow = rows.find((row) => row.includes('192.0.2.2')) ?? ''
    expect(failedRow.split('错误: 请求超时')).toHaveLength(3)
  })

  it('retains a lossless detail format for WALK results', () => {
    const csv = groupedResultsCSV([
      { target: '192.0.2.1:161', version: '2c', operation: 'walk', oid: '.1.3.6.1.1', type: 'Integer', value: '9', status: 'success', elapsedMs: 3, time: '2026-01-01T00:00:00Z' },
    ])
    expect(csv).toContain('"目标设备","端口","版本","操作","OID","类型","值"')
    expect(csv.split('\r\n')).toHaveLength(2)
  })

  it('escapes spreadsheet formulas in exported cells', () => {
    const csv = groupedResultsCSV([
      { target: '=1+1', version: '2c', operation: 'get', oid: '.1.3.6.1.1', type: 'OctetString', value: '@SUM(A1)', status: 'success', elapsedMs: 3, time: '2026-01-01T00:00:00Z' },
    ])
    expect(csv).toContain("'=1+1")
    expect(csv).toContain("'@SUM(A1)")
    expect(csv).not.toContain('OctetString:')
  })
})
