export type ResultLike = {
  target: string
  host?: string
  port?: number
  version?: string
  status: string
  error?: string
}

export type PingResultLike = {
  host: string
  reachable: boolean
  rttMs?: number
  error?: string
}

export type TargetState = 'reachable' | 'unreachable' | 'unchecked'

export type TargetSummary = {
  target: string
  host: string
  port?: number
  version: string
  state: TargetState
  rttMs?: number
  pingError?: string
  resultCount: number
  successCount: number
  errorCount: number
  lastError?: string
}

const TRANSPORT_ERROR_PATTERNS = [
  /timeout/i,
  /timed out/i,
  /deadline exceeded/i,
  /no route/i,
  /network is unreachable/i,
  /host is unreachable/i,
  /connection refused/i,
  /connection reset/i,
  /i\/o timeout/i,
  /dial udp/i,
  /sendto/i,
  /no such host/i,
  /lookup .* failed/i,
  /server misbehaving/i,
]

export function isTransportError(message: string | undefined) {
  if (!message) return true
  return TRANSPORT_ERROR_PATTERNS.some((pattern) => pattern.test(message))
}

export const TARGET_STATE_LABELS: Record<TargetState, string> = {
  reachable: 'ICMP 可达',
  unreachable: 'ICMP 不通',
  unchecked: '未 Ping',
}

function splitTarget(target: string): { host: string; port?: number } {
  const ipv6 = target.match(/^\[(.+)]:(\d+)$/)
  if (ipv6) return { host: ipv6[1], port: Number(ipv6[2]) }
  const separator = target.lastIndexOf(':')
  if (separator > 0 && /^\d+$/.test(target.slice(separator + 1))) {
    return { host: target.slice(0, separator), port: Number(target.slice(separator + 1)) }
  }
  return { host: target }
}

function hostKey(host: string) {
  return host.trim().toLowerCase()
}

// Network reachability comes exclusively from ICMP ping results. SNMP results
// are only attached as separate per-target counts and never change the state.
export function summarizeTargets(results: ResultLike[], pings: PingResultLike[] = []): TargetSummary[] {
  const summaries = new Map<string, TargetSummary>()
  const ensure = (host: string, target = host) => {
    const key = hostKey(host)
    let summary = summaries.get(key)
    if (!summary) {
      summary = {
        target,
        host,
        version: '',
        state: 'unchecked',
        resultCount: 0,
        successCount: 0,
        errorCount: 0,
      }
      summaries.set(key, summary)
    }
    return summary
  }

  for (const ping of pings) {
    const host = ping.host?.trim()
    if (!host) continue
    const summary = ensure(host)
    summary.state = ping.reachable ? 'reachable' : 'unreachable'
    if (ping.reachable) {
      summary.rttMs = ping.rttMs
      summary.pingError = undefined
    } else {
      summary.rttMs = undefined
      summary.pingError = ping.error || 'ICMP 请求超时'
    }
  }

  for (const result of results) {
    const address = splitTarget(result.target)
    const host = (result.host ?? address.host).trim()
    if (!host) continue
    const summary = ensure(host, result.target)
    if (result.port ?? address.port) summary.port = result.port ?? address.port
    if (result.version) summary.version = result.version
    summary.resultCount++
    if (result.status === 'success') {
      summary.successCount++
    } else {
      summary.errorCount++
      if (!summary.lastError && result.error) summary.lastError = result.error
    }
  }
  return [...summaries.values()]
}
