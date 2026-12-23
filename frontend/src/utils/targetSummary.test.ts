import { describe, expect, it } from 'vitest'
import { isTransportError, summarizeTargets } from './targetSummary'

describe('summarizeTargets', () => {
  it('marks a target reachable when at least one OID returns success', () => {
    const [summary] = summarizeTargets([
      { target: '192.0.2.1:161', host: '192.0.2.1', port: 161, version: '2c', status: 'success' },
      { target: '192.0.2.1:161', host: '192.0.2.1', port: 161, version: '2c', status: 'error', error: 'request timeout (after 1 retries)' },
    ])
    expect(summary.state).toBe('reachable')
    expect(summary.resultCount).toBe(2)
    expect(summary.successCount).toBe(1)
    expect(summary.errorCount).toBe(1)
  })

  it('marks a target unreachable when every failure is a transport error', () => {
    const [summary] = summarizeTargets([
      { target: '192.0.2.2:161', version: '2c', status: 'error', error: 'request timeout (after 1 retries)' },
      { target: '192.0.2.2:161', version: '2c', status: 'error', error: 'read udp 192.0.2.5:50000->192.0.2.2:161: i/o timeout' },
    ])
    expect(summary.state).toBe('unreachable')
    expect(summary.host).toBe('192.0.2.2')
    expect(summary.port).toBe(161)
    expect(summary.successCount).toBe(0)
    expect(summary.errorCount).toBe(2)
    expect(summary.lastError).toContain('timeout')
  })

  it('marks a target as responding with error when SNMP-level errors are returned', () => {
    const [summary] = summarizeTargets([
      { target: '[2001:db8::1]:1161', version: '3', status: 'error', error: 'SNMP 错误：authorizationError' },
    ])
    expect(summary.state).toBe('error')
    expect(summary.host).toBe('2001:db8::1')
    expect(summary.port).toBe(1161)
  })

  it('separates multiple targets and detects transport errors', () => {
    const summaries = summarizeTargets([
      { target: '192.0.2.1:161', version: '2c', status: 'success' },
      { target: '192.0.2.3:161', version: '2c', status: 'error', error: 'no route to host' },
    ])
    expect(summaries.map((item) => item.state)).toEqual(['reachable', 'unreachable'])
    expect(isTransportError('context canceled')).toBe(false)
    expect(isTransportError(undefined)).toBe(true)
  })
})
