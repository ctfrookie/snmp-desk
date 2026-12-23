export type ResultLike = {
  target: string
  host?: string
  port?: number
  version?: string
  status: string
  error?: string
}

export type TargetState = 'reachable' | 'unreachable' | 'error' | 'pending'

export type TargetSummary = {
  target: string
  host: string
  port?: number
  version: string
  state: TargetState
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
  reachable: '网络可达',
  unreachable: '网络不通',
  error: '响应异常',
  pending: '等待结果',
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

export function summarizeTargets(results: ResultLike[]): TargetSummary[] {
  const summaries = new Map<string, TargetSummary & { transportErrors: number }>()
  for (const result of results) {
    let summary = summaries.get(result.target)
    if (!summary) {
      const address = splitTarget(result.target)
      summary = {
        target: result.target,
        host: result.host ?? address.host,
        port: result.port ?? address.port,
        version: result.version ?? '',
        state: 'pending',
        resultCount: 0,
        successCount: 0,
        errorCount: 0,
        transportErrors: 0,
      }
      summaries.set(result.target, summary)
    }
    summary.resultCount++
    if (result.status === 'success') {
      summary.successCount++
    } else {
      summary.errorCount++
      if (isTransportError(result.error)) summary.transportErrors++
      if (!summary.lastError && result.error) summary.lastError = result.error
    }
  }
  return [...summaries.values()].map(({ transportErrors, ...summary }) => {
    const state: TargetState = summary.successCount > 0
      ? 'reachable'
      : summary.errorCount === 0
        ? 'pending'
        : transportErrors === summary.errorCount
          ? 'unreachable'
          : 'error'
    return { ...summary, state }
  })
}
