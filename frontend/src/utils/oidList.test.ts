import { describe, expect, it } from 'vitest'
import { exportOidCSV, isValidOid, mergeOidEntries, parseOidRows, parseOidText, oidKey } from './oidList'

describe('oid list', () => {
  it('parses CSV with a header, notes and enabled flags', () => {
    const result = parseOidText(
      [
        'OID,备注,启用',
        '.1.3.6.1.2.1.1.1.0,"sysDescr, 系统描述",是',
        '.1.3.6.1.2.1.1.5.0,sysName,否',
        'not-an-oid,坏行,是',
        '.1.3.6.1.2.1.1.1.0,重复,是',
      ].join('\n'),
    )
    expect(result.skipped).toBe(1)
    expect(result.entries).toEqual([
      { oid: '.1.3.6.1.2.1.1.1.0', note: 'sysDescr, 系统描述', enabled: true },
      { oid: '.1.3.6.1.2.1.1.5.0', note: 'sysName', enabled: false },
    ])
  })

  it('parses TXT lines with optional remarks', () => {
    const result = parseOidText(['# comment', '.1.3.6.1.2.1.1.3.0 sysUpTime 运行时长', '1.3.6.1.2.1.1.4.0'].join('\n'))
    expect(result.entries).toEqual([
      { oid: '.1.3.6.1.2.1.1.3.0', note: 'sysUpTime 运行时长', enabled: true },
      { oid: '1.3.6.1.2.1.1.4.0', note: '', enabled: true },
    ])
  })

  it('parses tab separated rows and keeps enabled by default', () => {
    const result = parseOidRows([['.1.3.6.1.2.1.2.1.0', '接口数量', 'true']])
    expect(result.entries[0]).toEqual({ oid: '.1.3.6.1.2.1.2.1.0', note: '接口数量', enabled: true })
  })

  it('merges entries without duplicating equivalent OIDs', () => {
    const merged = mergeOidEntries(
      [{ oid: '.1.3.6.1', note: '', enabled: true }],
      [
        { oid: '1.3.6.1', note: 'iso 根', enabled: true },
        { oid: '.1.3.6.1.2', note: 'mgmt', enabled: false },
      ],
    )
    expect(merged).toEqual([
      { oid: '.1.3.6.1', note: 'iso 根', enabled: true },
      { oid: '.1.3.6.1.2', note: 'mgmt', enabled: false },
    ])
    expect(oidKey('.1.3.6')).toBe('1.3.6')
  })

  it('exports CSV with formula escaping and validation', () => {
    expect(isValidOid(' .1.3.6 ')).toBe(true)
    expect(isValidOid('.1.3.a')).toBe(false)
    const csv = exportOidCSV([
      { oid: '.1.3.6.1', note: '=HYPERLINK("x")', enabled: true },
      { oid: 'bad', note: '', enabled: true },
    ])
    expect(csv).toContain('"OID","备注","启用"')
    expect(csv).toContain("'=HYPERLINK")
    expect(csv).not.toContain('bad')
  })
})
