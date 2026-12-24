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
      { oid: '.1.3.6.1.2.1.1.1.0', note: 'sysDescr, 系统描述', enabled: true, group: '' },
      { oid: '.1.3.6.1.2.1.1.5.0', note: 'sysName', enabled: false, group: '' },
    ])
  })

  it('parses TXT lines with optional remarks', () => {
    const result = parseOidText(['# comment', '.1.3.6.1.2.1.1.3.0 sysUpTime 运行时长', '1.3.6.1.2.1.1.4.0'].join('\n'))
    expect(result.entries).toEqual([
      { oid: '.1.3.6.1.2.1.1.3.0', note: 'sysUpTime 运行时长', enabled: true, group: '' },
      { oid: '1.3.6.1.2.1.1.4.0', note: '', enabled: true, group: '' },
    ])
  })

  it('parses tab separated rows and keeps enabled by default', () => {
    const result = parseOidRows([['.1.3.6.1.2.1.2.1.0', '接口数量', 'true']])
    expect(result.entries[0]).toEqual({ oid: '.1.3.6.1.2.1.2.1.0', note: '接口数量', enabled: true, group: '' })
  })

  it('merges entries without duplicating equivalent OIDs', () => {
    const merged = mergeOidEntries(
      [{ oid: '.1.3.6.1', note: '', enabled: true, group: '' }],
      [
        { oid: '1.3.6.1', note: 'iso 根', enabled: true, group: '' },
        { oid: '.1.3.6.1.2', note: 'mgmt', enabled: false, group: '' },
      ],
    )
    expect(merged).toEqual([
      { oid: '.1.3.6.1', note: 'iso 根', enabled: true, group: '' },
      { oid: '.1.3.6.1.2', note: 'mgmt', enabled: false, group: '' },
    ])
    expect(oidKey('.1.3.6')).toBe('1.3.6')
  })

  it('parses optional group column and detects the group header', () => {
    const result = parseOidText(
      [
        'OID,备注,启用,分组',
        '.1.3.6.1.2.1.1.1.0,sysDescr,是,基础',
        '.1.3.6.1.2.1.1.5.0,sysName,否,华为',
        '.1.3.6.1.2.1.1.3.0,sysUpTime,是,',
      ].join('\n'),
    )
    expect(result.entries).toEqual([
      { oid: '.1.3.6.1.2.1.1.1.0', note: 'sysDescr', enabled: true, group: '基础' },
      { oid: '.1.3.6.1.2.1.1.5.0', note: 'sysName', enabled: false, group: '华为' },
      { oid: '.1.3.6.1.2.1.1.3.0', note: 'sysUpTime', enabled: true, group: '' },
    ])
  })

  it('normalizes long group names and keeps existing groups when merging', () => {
    const longGroup = 'x'.repeat(200)
    const [entry] = parseOidText(`.1.3.6.1,note,是,${longGroup}`).entries
    expect(entry.group).toBe('x'.repeat(64))

    const merged = mergeOidEntries(
      [{ oid: '.1.3.6', note: '', enabled: true, group: '' }],
      [{ oid: '.1.3.6', note: '', enabled: true, group: '接口' }],
    )
    expect(merged[0].group).toBe('接口')
  })

  it('exports CSV with formula escaping and validation', () => {
    expect(isValidOid(' .1.3.6 ')).toBe(true)
    expect(isValidOid('.1.3.a')).toBe(false)
    const csv = exportOidCSV([
      { oid: '.1.3.6.1', note: '=HYPERLINK("x")', enabled: true, group: '基础' },
      { oid: 'bad', note: '', enabled: true, group: '' },
    ])
    expect(csv).toContain('"OID","备注","启用","分组"')
    expect(csv).toContain("'=HYPERLINK")
    expect(csv).not.toContain('bad')
  })
})
