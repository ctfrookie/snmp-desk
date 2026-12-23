import { describe, expect, it } from 'vitest'
import { isTransportError, summarizeTargets } from './targetSummary'

describe('summarizeTargets', () => {
  it('uses ICMP ping as the only reachability state and keeps SNMP counts separate', () => {
    const [summary] = summarizeTargets(
      [
        { target: '192.0.2.1:161', host: '192.0.2.1', port: 161, version: '2c', status: 'success' },
        { target: '192.0.2.1:161', host: '192.0.2.1', port: 161, version: '2c', status: 'error', error: 'request timeout (after 1 retries)' },
      ],
      [{ host: '192.0.2.1', reachable: true, rttMs: 12 }],
    )
    expect(summary.state).toBe('reachable')
    expect(summary.rttMs).toBe(12)
    expect(summary.port).toBe(161)
    expect(summary.version).toBe('2c')
    expect(summary.resultCount).toBe(2)
    expect(summary.successCount).toBe(1)
    expect(summary.errorCount).toBe(1)
  })

  it('marks a target ICMP unreachable independently of SNMP results', () => {
    const [summary] = summarizeTargets(
      [{ target: '192.0.2.2:161', version: '2c', status: 'success' }],
      [{ host: '192.0.2.2', reachable: false, error: 'ICMP 请求超时' }],
    )
    expect(summary.state).toBe('unreachable')
    expect(summary.pingError).toBe('ICMP 请求超时')
    expect(summary.successCount).toBe(1)
  })

  it('does not infer network reachability from SNMP errors', () => {
    const [summary] = summarizeTargets([
      { target: '192.0.2.2:161', version: '2c', status: 'error', error: 'request timeout (after 1 retries)' },
    ])
    expect(summary.state).toBe('unchecked')
    expect(summary.host).toBe('192.0.2.2')
    expect(summary.port).toBe(161)
    expect(summary.errorCount).toBe(1)
  })

  it('keeps ping-only targets and parses IPv6 addresses', () => {
    const summaries = summarizeTargets(
      [{ target: '[2001:db8::1]:1161', version: '3', status: 'error', error: 'SNMP 错误：authorizationError' }],
      [{ host: '2001:db8::2', reachable: true, rttMs: 3 }],
    )
    expect(summaries.map((item) => item.state)).toEqual(['reachable', 'unchecked'])
    const ipv6 = summaries[1]
    expect(ipv6.host).toBe('2001:db8::1')
    expect(ipv6.port).toBe(1161)
    expect(ipv6.resultCount).toBe(1)
    expect(isTransportError('context canceled')).toBe(false)
    expect(isTransportError(undefined)).toBe(true)
  })
})
