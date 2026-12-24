<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { desktopRuntime } from './utils/desktopWindow'
import { pickBrowserFiles, pickDesktopImportFiles, type DesktopImportKind } from './utils/desktopFiles'
import { groupedResultsCSV, groupedResultsRows } from './utils/groupedCsv'
import { mibEntriesToOidRows, parseMibTexts } from './utils/mibParser'
import { exportOidCSV, exportOidRows, isValidOid, mergeOidEntries, parseGroupName, parseOidRows, parseOidText, type OidEntry } from './utils/oidList'
import { normalizePageSize, paginate } from './utils/pagination'
import { CONFIG_SCHEMA_VERSION, clearStoredConfig, createDefaultConfig, loadStoredConfig, saveStoredConfig, type StoredConfig } from './utils/configStorage'
import { summarizeTargets, TARGET_STATE_LABELS } from './utils/targetSummary'

type Operation = 'get' | 'getnext' | 'walk' | 'set'
type ResultRow = {
  target: string
  version: string
  operation: string
  oid: string
  type?: string
  value?: string
  status: 'success' | 'error'
  error?: string
  elapsedMs: number
  time: string
}
type Job = {
  id: string
  status: 'queued' | 'running' | 'completed' | 'cancelled' | 'failed'
  total: number
  completed: number
  success: number
  failed: number
  truncated: boolean
  createdAt: string
  updatedAt: string
  results: ResultRow[]
}
type HistoryEntry = Omit<Job, 'results'>
type AuditEntry = { action: string; target: string; oid: string; valueType: string; status: string; createdAt: string }
type TrapEvent = { id: number; source: string; version: string; pduType: string; receivedAt: string; variables: Array<{ oid: string; type: string; value: string }> }
type TrapStatus = { running: boolean; bind: string; version: string; community?: string; count: number; dropped: number; error?: string }
type PingResult = { host: string; reachable: boolean; rttMs?: number; error?: string }
type PingReport = { results: PingResult[]; total: number; reachable: number; unreachable: number; timeoutMs: number }

const MAX_PING_TARGETS = 1024
const OID_PICKER_PAGE_SIZE = 50

type OidRow = OidEntry & { id: number }

let nextOidRowId = 1
function createOidRow(oid = '', note = '', enabled = true, group = ''): OidRow {
  return { id: nextOidRowId++, oid, note, enabled, group }
}

const hostsText = ref('')
const oidEntries = ref<OidRow[]>([
  createOidRow('.1.3.6.1.2.1.1.1.0', 'sysDescr · 系统描述', true, '基础'),
  createOidRow('.1.3.6.1.2.1.1.5.0', 'sysName · 设备名称', true, '基础'),
])
const oidNotice = ref('')
const importGroup = ref('')
const importingOids = ref(false)
const importingMib = ref(false)
const version = ref('2c')
const operation = ref<Operation>('get')
const community = ref('public')
const showCommunity = ref(false)
const port = ref(161)
const concurrency = ref(8)
const timeoutMs = ref(2000)
const retries = ref(1)
const walkLimit = ref(100)
const setType = ref('OctetString')
const setValue = ref('')
const securityLevel = ref('authPriv')
const authProtocol = ref('SHA')
const authPassword = ref('')
const privProtocol = ref('AES')
const privPassword = ref('')
const username = ref('')
const serverSetAllowed = ref(false)
const token = ref(sessionStorage.getItem('snmpdesk-token') ?? '')
const job = ref<Job | null>(null)
const activeJobId = ref('')
const results = ref<ResultRow[]>([])
const pingResults = ref<PingResult[]>([])
const pinging = ref(false)
const pingNotice = ref('')
const oidPickerOpen = ref(false)
const oidPickerSearch = ref('')
const oidPickerGroup = ref('')
const oidPickerPage = ref(1)
const oidPickerSelection = ref<Set<number>>(new Set())
const historyItems = ref<HistoryEntry[]>([])
const auditEntries = ref<AuditEntry[]>([])
const trapStatus = ref<TrapStatus>({ running: false, bind: '', version: 'v1/v2c', count: 0, dropped: 0 })
const trapEvents = ref<TrapEvent[]>([])
const trapBind = ref('0.0.0.0:1162')
const trapCommunity = ref('')
const trapBusy = ref(false)
const selectedHistory = ref('')
const errorMessage = ref('')
const filterText = ref('')
const statusSort = ref<'none' | 'success' | 'error'>('none')
const pageSizeMode = ref<'10' | '50' | '100' | 'custom'>('50')
const customPageSize = ref(20)
const currentPage = ref(1)
const busy = ref(false)
const importing = ref(false)
const desktopWindow = ref(desktopRuntime())
const windowMaximised = ref(false)
let pollCancelled = false
let trapPollTimer = 0
let pingAbortController: AbortController | null = null

const hosts = computed(() => [...new Set(hostsText.value.split(/\r?\n/).map((value) => value.trim()).filter((value) => value && !value.startsWith('#')))])
const maxTargets = 10000
const cidrRanges = computed(() => hosts.value.filter((host) => host.includes('/')))
const targetPreview = computed(() => previewTargetCount(hosts.value))
const oids = computed(() => {
  const seen = new Set<string>()
  const list: string[] = []
  for (const entry of oidEntries.value) {
    if (!entry.enabled) continue
    const oid = entry.oid.trim()
    if (!oid || seen.has(oid)) continue
    seen.add(oid)
    list.push(oid)
  }
  return list
})
const allOidsEnabled = computed({
  get: () => oidEntries.value.length > 0 && oidEntries.value.every((entry) => entry.enabled),
  set: (value: boolean) => { oidEntries.value.forEach((entry) => { entry.enabled = value }) },
})
const oidGroupNames = computed(() => {
  const names: string[] = []
  const seen = new Set<string>()
  for (const entry of oidEntries.value) {
    const group = entry.group.trim()
    if (!group || seen.has(group)) continue
    seen.add(group)
    names.push(group)
  }
  return names
})
const hasUngroupedOids = computed(() => oidEntries.value.some((entry) => !entry.group.trim()))
const collapsedOidGroups = ref<Set<string>>(new Set())
const groupedOidEntries = computed(() => {
  const groups: Array<{ name: string; entries: OidRow[] }> = []
  const index = new Map<string, { name: string; entries: OidRow[] }>()
  for (const entry of oidEntries.value) {
    const name = entry.group.trim() || '未分组'
    let bucket = index.get(name)
    if (!bucket) {
      bucket = { name, entries: [] }
      index.set(name, bucket)
      groups.push(bucket)
    }
    bucket.entries.push(entry)
  }
  const ungrouped = groups.findIndex((group) => group.name === '未分组')
  if (ungrouped >= 0 && ungrouped !== groups.length - 1) groups.push(groups.splice(ungrouped, 1)[0])
  return groups
})
const oidGroupSummary = computed(() => groupedOidEntries.value.map((group) => `${group.name} (${group.entries.length})`).join(' · '))

function toggleOidGroup(name: string) {
  const next = new Set(collapsedOidGroups.value)
  if (next.has(name)) next.delete(name)
  else next.add(name)
  collapsedOidGroups.value = next
}

function updateGroupFromInput(entry: OidRow) {
  entry.group = parseGroupName(entry.group)
}
const oidNotes = computed(() => {
  const map = new Map<string, string>()
  for (const entry of oidEntries.value) {
    const oid = entry.oid.trim()
    const note = entry.note.trim()
    if (!oid || !note) continue
    const key = oid.replace(/^\.+/, '')
    if (!map.has(key)) map.set(key, note)
  }
  return map
})
const progress = computed(() => job.value?.total ? Math.round((job.value.completed / job.value.total) * 100) : 0)
const visibleResults = computed(() => {
  const search = filterText.value.trim().toLowerCase()
  const filtered = search
    ? results.value.filter((row) => [row.target, row.oid, row.value, row.error, row.type].some((value) => value?.toLowerCase().includes(search)))
    : results.value
  if (statusSort.value === 'none') return filtered
  const successFirst = statusSort.value === 'success'
  return [...filtered].sort((a, b) => {
    const aSuccess = a.status === 'success'
    const bSuccess = b.status === 'success'
    if (aSuccess === bSuccess) return 0
    return aSuccess === successFirst ? -1 : 1
  })
})
const effectivePageSize = computed(() => pageSizeMode.value === 'custom' ? normalizePageSize(customPageSize.value, 20) : Number(pageSizeMode.value))
const resultPage = computed(() => paginate(visibleResults.value, currentPage.value, effectivePageSize.value))
const pagedResults = computed(() => resultPage.value.items)
const targetSummaries = computed(() => summarizeTargets(results.value, pingResults.value))
const displayedTargets = computed(() => targetSummaries.value.slice(0, 300))
const reachableTargetCount = computed(() => targetSummaries.value.filter((item) => item.state === 'reachable').length)
const unreachableTargetCount = computed(() => targetSummaries.value.filter((item) => item.state === 'unreachable').length)
const uncheckedTargetCount = computed(() => targetSummaries.value.filter((item) => item.state === 'unchecked').length)
const hasPingResults = computed(() => pingResults.value.length > 0)
const networkReachTotal = computed(() => targetSummaries.value.length || targetPreview.value || hosts.value.length)
const networkReachNote = computed(() => {
  const total = networkReachTotal.value
  if (!total) return '请先填写目标设备'
  if (!hasPingResults.value) return `未执行 ICMP Ping · 共 ${total} 个 IP`
  if (unreachableTargetCount.value === 0 && uncheckedTargetCount.value === 0) return `全部 ${total} 个 IP 可达`
  return `不通 ${unreachableTargetCount.value} · 未 Ping ${uncheckedTargetCount.value} · 共 ${total} 个`
})
const networkReachClass = computed(() => {
  if (!hasPingResults.value) return ''
  if (unreachableTargetCount.value > 0) return 'metric-red'
  if (uncheckedTargetCount.value === 0) return 'metric-green'
  return ''
})
const oidPickerSelectedCount = computed(() => oidEntries.value.filter((entry) => oidPickerSelection.value.has(entry.id)).length)
const filteredPickerEntries = computed(() => {
  const search = oidPickerSearch.value.trim().toLowerCase()
  const group = oidPickerGroup.value
  return oidEntries.value.filter((entry) => {
    const entryGroup = entry.group.trim()
    if (group === '__ungrouped__' && entryGroup) return false
    if (group && group !== '__ungrouped__' && entryGroup !== group) return false
    if (!search) return true
    return [entry.oid, entry.note, entry.group].some((value) => value.toLowerCase().includes(search))
  })
})
const oidPickerPageCount = computed(() => Math.max(1, Math.ceil(filteredPickerEntries.value.length / OID_PICKER_PAGE_SIZE)))
const oidPickerPagedEntries = computed(() => {
  const page = Math.min(Math.max(1, oidPickerPage.value), oidPickerPageCount.value)
  const start = (page - 1) * OID_PICKER_PAGE_SIZE
  return filteredPickerEntries.value.slice(start, start + OID_PICKER_PAGE_SIZE)
})
const oidPickerRangeText = computed(() => {
  if (!filteredPickerEntries.value.length) return '共 0 项'
  const page = Math.min(Math.max(1, oidPickerPage.value), oidPickerPageCount.value)
  const start = (page - 1) * OID_PICKER_PAGE_SIZE + 1
  const end = Math.min(page * OID_PICKER_PAGE_SIZE, filteredPickerEntries.value.length)
  return `第 ${start}–${end} 项 / 共 ${filteredPickerEntries.value.length} 项`
})
const isRunning = computed(() => busy.value && !!activeJobId.value)
const pingTimeoutMs = computed(() => Math.min(5000, Math.max(250, Math.round(Number(timeoutMs.value) || 0) || 1000)))

watch([filterText, statusSort, effectivePageSize, results], () => { currentPage.value = 1 })
watch([oidPickerSearch, oidPickerGroup, oidPickerOpen], () => { oidPickerPage.value = 1 })
watch(hosts, () => {
  if (!pinging.value) pingResults.value = []
})

function buildStoredConfig(): StoredConfig {
  return {
    schemaVersion: CONFIG_SCHEMA_VERSION,
    hostsText: hostsText.value,
    oidEntries: oidEntries.value.map(({ oid, note, enabled, group }) => ({ oid, note, enabled, group })),
    version: version.value as StoredConfig['version'],
    operation: operation.value,
    port: port.value,
    concurrency: concurrency.value,
    timeoutMs: timeoutMs.value,
    retries: retries.value,
    walkLimit: walkLimit.value,
    username: username.value,
    securityLevel: securityLevel.value as StoredConfig['securityLevel'],
    authProtocol: authProtocol.value,
    privProtocol: privProtocol.value,
    setType: setType.value,
    trapBind: trapBind.value,
    pageSizeMode: pageSizeMode.value,
    customPageSize: customPageSize.value,
  }
}

function applyStoredConfig(config: StoredConfig) {
  hostsText.value = config.hostsText
  oidEntries.value = config.oidEntries.map((entry) => createOidRow(entry.oid, entry.note, entry.enabled, entry.group))
  version.value = config.version
  operation.value = config.operation
  port.value = config.port
  concurrency.value = config.concurrency
  timeoutMs.value = config.timeoutMs
  retries.value = config.retries
  walkLimit.value = config.walkLimit
  username.value = config.username
  securityLevel.value = config.securityLevel
  authProtocol.value = config.authProtocol
  privProtocol.value = config.privProtocol
  setType.value = config.setType
  trapBind.value = config.trapBind
  pageSizeMode.value = config.pageSizeMode
  customPageSize.value = config.customPageSize
}

function resetStoredConfig() {
  if (!window.confirm('确定清除已保存的配置并恢复默认值吗？当前填写的目标和 OID 会重置，community、口令、写入值和 Token 不受影响。')) return
  clearStoredConfig()
  applyStoredConfig(createDefaultConfig())
  oidNotice.value = '已恢复默认配置。'
}

const storedConfig = loadStoredConfig()
if (storedConfig) applyStoredConfig(storedConfig)
watch(
  [hostsText, oidEntries, version, operation, port, concurrency, timeoutMs, retries, walkLimit, username, securityLevel, authProtocol, privProtocol, setType, trapBind, pageSizeMode, customPageSize],
  () => { saveStoredConfig(buildStoredConfig()) },
  { deep: true },
)

function headers(json = false): HeadersInit {
  const result: Record<string, string> = {}
  if (json) result['Content-Type'] = 'application/json'
  if (token.value.trim()) result.Authorization = `Bearer ${token.value.trim()}`
  return result
}

function addressToBigInt(address: string, version: 4 | 6): bigint | undefined {
  if (version === 4) {
    const parts = address.split('.')
    if (parts.length !== 4 || parts.some((part) => !/^\d{1,3}$/.test(part) || Number(part) > 255)) return undefined
    return parts.reduce((value, part) => (value << 8n) | BigInt(part), 0n)
  }
  const halves = address.split('::')
  if (halves.length > 2) return undefined
  const left = halves[0] ? halves[0].split(':') : []
  const right = halves.length === 2 && halves[1] ? halves[1].split(':') : []
  if ([...left, ...right].some((part) => !/^[\da-f]{1,4}$/i.test(part))) return undefined
  const words = halves.length === 1 ? left : [...left, ...Array(8 - left.length - right.length).fill('0'), ...right]
  if (words.length !== 8) return undefined
  return words.reduce((value, part) => (value << 16n) | BigInt(`0x${part}`), 0n)
}

function previewTargetCount(entries: string[]) {
  let total = 0n
  for (const entry of entries) {
    const slash = entry.lastIndexOf('/')
    if (slash < 0) {
      total++
      continue
    }
    const address = entry.slice(0, slash)
    const bits = Number(entry.slice(slash + 1))
    const isIPv4 = address.includes('.') && !address.includes(':')
    const versionBits = isIPv4 ? 32 : 128
    if (!Number.isInteger(bits) || bits < 0 || bits > versionBits || addressToBigInt(address, isIPv4 ? 4 : 6) === undefined) return undefined
    let count = 1n << BigInt(versionBits - bits)
    if (isIPv4 && bits <= 30) count -= 2n
    total += count
    if (total > BigInt(maxTargets)) return maxTargets + 1
  }
  return Number(total)
}

function formatCidrPreviewCount(value: number | undefined) {
  return value === undefined ? 'CIDR 格式无效' : value > maxTargets ? `超过 ${maxTargets.toLocaleString()} 个设备上限` : `${value.toLocaleString()} 个具体地址`
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const requestHeaders = new Headers(headers(init?.body !== undefined))
  new Headers(init?.headers).forEach((value, key) => requestHeaders.set(key, value))
  const response = await fetch(path, { ...init, headers: requestHeaders })
  const body = await response.json().catch(() => ({})) as T & { error?: string }
  if (!response.ok) throw new Error(body.error || `请求失败 (${response.status})`)
  return body
}

async function runTest() {
  errorMessage.value = ''
  if (activeJobId.value && !busy.value) {
    busy.value = true
    pollCancelled = false
    try {
      await pollJob(activeJobId.value)
      activeJobId.value = ''
    } catch (error) {
      errorMessage.value = error instanceof Error ? error.message : '恢复任务失败。'
    } finally {
      busy.value = false
    }
    return
  }
  results.value = []
  job.value = null
  if (!hosts.value.length) {
    errorMessage.value = '请至少填写一个明确授权的设备地址。'
    return
  }
  if (targetPreview.value === undefined) {
    errorMessage.value = 'CIDR 格式无效，请检查地址和前缀长度。'
    return
  }
  if (targetPreview.value > maxTargets) {
    errorMessage.value = `CIDR 展开后超过 ${maxTargets.toLocaleString()} 个目标的安全上限，请拆分或缩小地址段。`
    return
  }
  if (cidrRanges.value.length && !window.confirm(`将按显式清单测试 ${formatCidrPreviewCount(targetPreview.value)}。\nIPv4 /0–/30 会跳过网络地址和广播地址；/31、/32 与 IPv6 按前缀包含地址。\n继续吗？`)) return
  const selectedOids = oidEntries.value.filter((entry) => entry.enabled && entry.oid.trim())
  if (!selectedOids.length) {
    errorMessage.value = '请至少勾选一个 OID。'
    return
  }
  const invalidOid = selectedOids.find((entry) => !isValidOid(entry.oid))
  if (invalidOid) {
    errorMessage.value = `OID 格式无效：${invalidOid.oid.trim() || '(空)'}。请使用数字形式，例如 .1.3.6.1.2.1.1.1.0。`
    return
  }
  if (oids.value.length > 30) {
    errorMessage.value = '单个任务最多支持 30 个 OID，请取消勾选部分 OID。'
    return
  }
  if (!Number.isInteger(port.value) || port.value < 1 || port.value > 65535) {
    errorMessage.value = '端口必须在 1 到 65535 之间。'
    return
  }
  if (version.value === '3' && securityLevel.value !== 'noAuthNoPriv' && authPassword.value.length < 8) {
    errorMessage.value = 'SNMPv3 认证口令至少需要 8 个字符。'
    return
  }
  if (version.value === '3' && securityLevel.value === 'authPriv' && privPassword.value.length < 8) {
    errorMessage.value = 'SNMPv3 隐私口令至少需要 8 个字符。'
    return
  }
  if (operation.value === 'set') {
    if (hosts.value.length !== 1 || cidrRanges.value.length || oids.value.length !== 1) {
      errorMessage.value = '为防止误修改，SET 仅允许一个明确目标和一个 OID。'
      return
    }
    const target = hosts.value[0]
    if (!window.confirm(`即将向 ${target}:${port.value} 写入 OID ${oids.value[0]}。\n类型：${setType.value}\n值：${setValue.value}\n写入可能改变设备配置，且无法自动撤销。确认继续？`)) return
  }
  if (token.value.trim()) sessionStorage.setItem('snmpdesk-token', token.value.trim())
  else sessionStorage.removeItem('snmpdesk-token')

  busy.value = true
  pollCancelled = false
  try {
    const requestBody = {
      targets: hosts.value.map((host) => ({
        host,
        port: port.value,
        version: version.value,
        community: version.value === '3' ? undefined : community.value,
        v3: version.value === '3' ? {
          username: username.value,
          securityLevel: securityLevel.value,
          authProtocol: authProtocol.value,
          authPassword: authPassword.value,
          privProtocol: privProtocol.value,
          privPassword: privPassword.value,
        } : undefined,
      })),
      oids: oids.value,
      operation: operation.value,
      concurrency: concurrency.value,
      timeoutMs: timeoutMs.value,
      retries: retries.value,
      walkLimit: walkLimit.value,
      setEnabled: operation.value === 'set',
      setConfirmed: operation.value === 'set',
      setType: operation.value === 'set' ? setType.value : undefined,
      setValue: operation.value === 'set' ? setValue.value : undefined,
    }
    const started = await request<Job>('/api/jobs', { method: 'POST', body: JSON.stringify(requestBody) })
    activeJobId.value = started.id
    job.value = started
    await pollJob(started.id)
    activeJobId.value = ''
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '任务启动失败。'
  } finally {
    busy.value = false
  }
}

async function pollJob(id: string) {
  let consecutiveFailures = 0
  while (!pollCancelled) {
    let current: Job
    try {
      current = await request<Job>(`/api/jobs/${id}?summary=1`)
      consecutiveFailures = 0
    } catch (error) {
      consecutiveFailures++
      if (consecutiveFailures >= 5) throw error
      await new Promise((resolve) => window.setTimeout(resolve, Math.min(1000 * consecutiveFailures, 5000)))
      continue
    }
    job.value = current
    if (['completed', 'cancelled', 'failed'].includes(current.status)) {
      const completed = await request<Job>(`/api/jobs/${id}`)
      job.value = completed
      results.value = completed.results ?? []
      return
    }
    await new Promise((resolve) => window.setTimeout(resolve, 850))
  }
}

async function cancelJob() {
  if (!activeJobId.value) return
  try {
    await request(`/api/jobs/${activeJobId.value}/cancel`, { method: 'POST' })
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '取消请求失败。'
  }
}

async function loadHistory() {
  errorMessage.value = ''
  try {
    historyItems.value = await request<HistoryEntry[]>('/api/history')
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '读取历史记录失败。'
  }
}

async function openHistory() {
  if (!selectedHistory.value) return
  errorMessage.value = ''
  try {
    const record = await request<Job>(`/api/jobs/${selectedHistory.value}`)
    job.value = record
    results.value = record.results ?? []
    auditEntries.value = await request<AuditEntry[]>(`/api/history/${selectedHistory.value}/audit`)
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '读取历史任务失败。'
  }
}

async function deleteHistory() {
  if (!selectedHistory.value || !window.confirm('确定永久删除这条本地历史任务及其结果吗？')) return
  try {
    await request(`/api/history/${selectedHistory.value}`, { method: 'DELETE' })
    historyItems.value = historyItems.value.filter((item) => item.id !== selectedHistory.value)
    selectedHistory.value = ''
    results.value = []
    job.value = null
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '删除历史记录失败。'
  }
}

async function refreshTraps() {
  try {
    const snapshot = await request<{ status: TrapStatus; events: TrapEvent[] }>('/api/traps')
    trapStatus.value = snapshot.status
    trapEvents.value = snapshot.events
  } catch {
    // The event panel remains usable when the desktop/web service is temporarily disconnected.
  }
}

async function startTraps() {
  errorMessage.value = ''
  trapBusy.value = true
  try {
    await request<TrapStatus>('/api/traps/start', { method: 'POST', body: JSON.stringify({ bind: trapBind.value, community: trapCommunity.value }) })
    trapCommunity.value = ''
    await refreshTraps()
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '启动 Trap 接收器失败。'
  } finally {
    trapBusy.value = false
  }
}

async function stopTraps() {
  trapBusy.value = true
  try {
    await request('/api/traps/stop', { method: 'POST' })
    await refreshTraps()
  } finally {
    trapBusy.value = false
  }
}

async function clearTraps() {
  await request('/api/traps/events', { method: 'DELETE' })
  trapEvents.value = []
  await refreshTraps()
}

async function pickImportFiles(kind: DesktopImportKind, accept: string, multiple = false): Promise<File[]> {
  const desktopFiles = await pickDesktopImportFiles(kind)
  if (desktopFiles !== undefined) return desktopFiles
  return pickBrowserFiles(accept, multiple)
}

async function importTargets() {
  if (importing.value || busy.value) return
  errorMessage.value = ''
  try {
    const files = await pickImportFiles('targets', '.csv,.txt,.tsv,.xlsx')
    const file = files[0]
    if (!file) return
    importing.value = true
    if (file.size > 10 * 1024 * 1024) throw new Error('导入文件不能超过 10 MB。')
    let rows: string[]
    if (file.name.toLowerCase().endsWith('.xlsx')) {
      const ExcelJS = (await import('exceljs')).default
      const workbook = new ExcelJS.Workbook()
      await workbook.xlsx.load(await file.arrayBuffer())
      const sheet = workbook.worksheets[0]
      if (!sheet) throw new Error('Excel 文件中没有工作表。')
      rows = []
      sheet.eachRow((row) => {
        const value = row.getCell(1).text.trim()
        if (value) rows.push(value)
      })
    } else {
      const text = await file.text()
      rows = text.split(/\r?\n/).map(parseFirstColumn).filter(Boolean)
    }
    const withoutHeader = rows.filter((row, index) => !(index === 0 && /^(host|hostname|ip|address)$/i.test(row)))
    if (withoutHeader.length + hosts.value.length > maxTargets) throw new Error(`导入后目标行数超过 ${maxTargets.toLocaleString()} 条上限。`)
    hostsText.value = [...new Set([...hosts.value, ...withoutHeader])].join('\n')
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '无法读取导入文件。'
  } finally {
    importing.value = false
  }
}

function parseFirstColumn(line: string) {
  const first = line.match(/^\s*(?:"((?:""|[^"])*)"|([^,;\t]*))/)
  return (first?.[1] ?? first?.[2] ?? '').replaceAll('""', '"').trim()
}

function addOidRow() {
  oidEntries.value.push(createOidRow())
  oidNotice.value = ''
}

function removeOidRow(id: number) {
  oidEntries.value = oidEntries.value.filter((entry) => entry.id !== id)
  oidNotice.value = ''
}

function applyOidEntries(incoming: OidEntry[]) {
  const existing = oidEntries.value
  const merged = mergeOidEntries(existing, incoming)
  oidEntries.value = merged.map((entry, index) => ({ ...entry, id: existing[index]?.id ?? nextOidRowId++ }))
  return merged.length - existing.length
}

async function readOidFile(file: File): Promise<OidEntry[]> {
  const fallbackGroup = parseGroupName(importGroup.value)
  const applyFallback = (entries: OidEntry[]) =>
    fallbackGroup ? entries.map((entry) => ({ ...entry, group: entry.group || fallbackGroup })) : entries
  if (file.name.toLowerCase().endsWith('.xlsx')) {
    const ExcelJS = (await import('exceljs')).default
    const workbook = new ExcelJS.Workbook()
    await workbook.xlsx.load(await file.arrayBuffer())
    const sheet = workbook.worksheets[0]
    if (!sheet) throw new Error('Excel 文件中没有工作表。')
    const rows: string[][] = []
    sheet.eachRow((row) => {
      const values = [1, 2, 3, 4].map((column) => row.getCell(column).text.trim())
      if (values.some(Boolean)) rows.push(values)
    })
    return applyFallback(parseOidRows(rows).entries)
  }
  return applyFallback(parseOidText(await file.text()).entries)
}

async function importOids() {
  if (importingOids.value || busy.value) return
  errorMessage.value = ''
  oidNotice.value = ''
  try {
    const files = await pickImportFiles('oids', '.csv,.txt,.tsv,.xlsx')
    const file = files[0]
    if (!file) return
    importingOids.value = true
    if (file.size > 10 * 1024 * 1024) throw new Error('OID 导入文件不能超过 10 MB。')
    const entries = await readOidFile(file)
    if (!entries.length) throw new Error('文件中没有可用的数字 OID（支持列：OID、备注、启用、分组）。')
    const added = applyOidEntries(entries)
    oidNotice.value = `已从 ${file.name} 导入 OID：新增 ${added} 项，跳过重复 ${entries.length - added} 项。`
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '无法读取 OID 文件。'
  } finally {
    importingOids.value = false
  }
}

async function importMibs() {
  if (importingMib.value || busy.value) return
  errorMessage.value = ''
  oidNotice.value = ''
  try {
    const files = await pickImportFiles('mib', '.mib,.txt,.my,.smi', true)
    if (!files.length) return
    importingMib.value = true
    if (files.length > 20) throw new Error('一次最多导入 20 个 MIB 文件。')
    let totalBytes = 0
    const texts: string[] = []
    for (const file of files) {
      if (file.size > 10 * 1024 * 1024) throw new Error(`MIB 文件 ${file.name} 超过 10 MB 上限。`)
      totalBytes += file.size
      if (totalBytes > 20 * 1024 * 1024) throw new Error('一次导入的 MIB 文件总大小不能超过 20 MB。')
      texts.push(await file.text())
    }
    const entries = parseMibTexts(texts)
    if (!entries.length) throw new Error('未从 MIB 文件解析出 OBJECT-TYPE OID；请确认文件为文本格式的 SMIv2 MIB。')
    const added = applyOidEntries(mibEntriesToOidRows(entries, parseGroupName(importGroup.value)))
    oidNotice.value = `已从 ${files.length} 个 MIB 文件解析出 ${entries.length} 个 OID：新增 ${added} 项，跳过重复 ${entries.length - added} 项。`
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '无法解析 MIB 文件。'
  } finally {
    importingMib.value = false
  }
}

function openOidPicker() {
  oidPickerSearch.value = ''
  oidPickerPage.value = 1
  oidPickerSelection.value = new Set(oidEntries.value.filter((entry) => entry.enabled).map((entry) => entry.id))
  oidPickerOpen.value = true
}

function closeOidPicker() {
  oidPickerOpen.value = false
}

function toggleOidPickerEntry(id: number) {
  const next = new Set(oidPickerSelection.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  oidPickerSelection.value = next
}

function selectAllFilteredPickerEntries() {
  const next = new Set(oidPickerSelection.value)
  filteredPickerEntries.value.forEach((entry) => next.add(entry.id))
  oidPickerSelection.value = next
}

function clearPickerSelection() {
  oidPickerSelection.value = new Set()
}

function confirmOidPicker() {
  const selected = oidPickerSelection.value
  oidEntries.value.forEach((entry) => { entry.enabled = selected.has(entry.id) })
  oidPickerOpen.value = false
}

function moveOidPickerPage(delta: number) {
  oidPickerPage.value = Math.min(Math.max(1, oidPickerPage.value + delta), oidPickerPageCount.value)
}

async function startPing() {
  errorMessage.value = ''
  pingNotice.value = ''
  if (!hosts.value.length) {
    errorMessage.value = '请至少填写一个明确授权的设备地址。'
    return
  }
  if (targetPreview.value === undefined) {
    errorMessage.value = 'CIDR 格式无效，请检查地址和前缀长度。'
    return
  }
  if (targetPreview.value > MAX_PING_TARGETS) {
    errorMessage.value = `ICMP Ping 单次最多检测 ${MAX_PING_TARGETS.toLocaleString()} 个目标，请缩小地址段或分批检测。`
    return
  }
  if (cidrRanges.value.length && !window.confirm(`将按显式清单对 ${formatCidrPreviewCount(targetPreview.value)} 执行 ICMP Ping。\n继续吗？`)) return
  pingAbortController?.abort()
  const controller = new AbortController()
  pingAbortController = controller
  pinging.value = true
  const startedAt = performance.now()
  try {
    const report = await request<PingReport>('/api/ping', {
      method: 'POST',
      body: JSON.stringify({ hosts: hosts.value, timeoutMs: pingTimeoutMs.value }),
      signal: controller.signal,
    })
    pingResults.value = report.results
    const elapsed = Math.round(performance.now() - startedAt)
    pingNotice.value = `ICMP Ping 完成：可达 ${report.reachable} / 不通 ${report.unreachable}（${elapsed} ms，超时 ${report.timeoutMs} ms）`
  } catch (error) {
    if (controller.signal.aborted) {
      pingNotice.value = '已取消 ICMP Ping。'
    } else {
      errorMessage.value = error instanceof Error ? error.message : 'ICMP Ping 失败。'
    }
  } finally {
    if (pingAbortController === controller) pingAbortController = null
    pinging.value = false
  }
}

function cancelPing() {
  pingAbortController?.abort()
}

function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  URL.revokeObjectURL(url)
}

function exportOidListCSV() {
  errorMessage.value = ''
  if (!oidEntries.value.some((entry) => isValidOid(entry.oid))) {
    errorMessage.value = '当前没有可导出的有效 OID。'
    return
  }
  const blob = new Blob(['\ufeff', exportOidCSV(oidEntries.value)], { type: 'text/csv;charset=utf-8' })
  downloadBlob(blob, `snmp-oids-${new Date().toISOString().replaceAll(':', '-')}.csv`)
}

async function exportOidListExcel() {
  errorMessage.value = ''
  if (!oidEntries.value.some((entry) => isValidOid(entry.oid))) {
    errorMessage.value = '当前没有可导出的有效 OID。'
    return
  }
  const ExcelJS = (await import('exceljs')).default
  const workbook = new ExcelJS.Workbook()
  workbook.creator = 'SNMP Desk'
  workbook.created = new Date()
  const sheet = workbook.addWorksheet('OID 列表')
  sheet.addRows(exportOidRows(oidEntries.value))
  sheet.views = [{ state: 'frozen', ySplit: 1 }]
  sheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } }
  sheet.getRow(1).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF4268EF' } }
  sheet.columns = [{ width: 30 }, { width: 54 }, { width: 10 }, { width: 16 }]
  const output = await workbook.xlsx.writeBuffer()
  downloadBlob(new Blob([output], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }), `snmp-oids-${new Date().toISOString().replaceAll(':', '-')}.xlsx`)
}

function oidNote(oid: string) {
  return oidNotes.value.get(oid.replace(/^\.+/, '')) ?? ''
}

function goToPage(page: number) {
  currentPage.value = Math.min(Math.max(1, page), resultPage.value.pageCount)
}

function cycleStatusSort() {
  statusSort.value = statusSort.value === 'none' ? 'success' : statusSort.value === 'success' ? 'error' : 'none'
}

function statusSortLabel() {
  if (statusSort.value === 'success') return '状态：成功在前'
  if (statusSort.value === 'error') return '状态：错误在前'
  return '状态：默认顺序'
}

function exportCSV() {
  const file = new Blob(['\ufeff', groupedResultsCSV(results.value)], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(file)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = `snmp-results-${new Date().toISOString().replaceAll(':', '-')}.csv`
  anchor.click()
  URL.revokeObjectURL(url)
}

async function exportExcel() {
  const ExcelJS = (await import('exceljs')).default
  const workbook = new ExcelJS.Workbook()
  workbook.creator = 'SNMP Desk'
  workbook.created = new Date()
  const sheet = workbook.addWorksheet(results.value.some((row) => row.operation === 'walk') ? 'WALK 明细' : 'SNMP 结果')
  sheet.addRows(groupedResultsRows(results.value))
  sheet.views = [{ state: 'frozen', ySplit: 1 }]
  sheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } }
  sheet.getRow(1).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF4268EF' } }
  sheet.columns.forEach((column) => { column.width = Math.min(Math.max(column.header?.toString().length ?? 12, 14), 42) })
  const output = await workbook.xlsx.writeBuffer()
  const file = new Blob([output], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })
  const url = URL.createObjectURL(file)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = `snmp-results-${new Date().toISOString().replaceAll(':', '-')}.xlsx`
  anchor.click()
  URL.revokeObjectURL(url)
}

function clearResults() {
  results.value = []
  job.value = null
  errorMessage.value = ''
}

function statusLabel(status?: Job['status']) {
  return ({ queued: '排队中', running: '执行中', completed: '已完成', cancelled: '已取消', failed: '失败' } as const)[status ?? 'queued']
}

function versionLabel(value: string) {
  return value === '1' ? 'v1' : value === '2c' ? 'v2c' : 'v3'
}

function formatTime(value: string) {
  return new Date(value).toLocaleTimeString('zh-CN', { hour12: false })
}

function syncWindowState() {
  windowMaximised.value = desktopWindow.value?.WindowIsMaximised?.() ?? false
}

function minimiseWindow() {
  desktopWindow.value?.WindowMinimise?.()
}

function toggleMaximiseWindow() {
  if (!desktopWindow.value) return
  desktopWindow.value.WindowToggleMaximise?.()
  window.setTimeout(syncWindowState, 60)
}

function closeWindow() {
  desktopWindow.value?.Quit?.()
}

onUnmounted(() => {
  pollCancelled = true
  pingAbortController?.abort()
  window.clearInterval(trapPollTimer)
  window.removeEventListener('resize', syncWindowState)
})
onMounted(() => {
  // The Wails runtime is injected before the app bundle, but re-check once in
  // case the desktop bridge appears later than the first render.
  if (!desktopWindow.value) desktopWindow.value = desktopRuntime()
  if (desktopWindow.value) {
    syncWindowState()
    window.addEventListener('resize', syncWindowState)
  }
  request<{ setAllowed: boolean }>('/api/health').then((health) => { serverSetAllowed.value = health.setAllowed }).catch(() => {})
  void refreshTraps()
  trapPollTimer = window.setInterval(() => { void refreshTraps() }, 2000)
})
</script>

<template>
  <div class="app-shell">
    <header class="topbar" :class="{ 'topbar-desktop': !!desktopWindow }" @dblclick="toggleMaximiseWindow">
      <a class="brand" href="#" aria-label="SNMP Desk 首页">
        <img class="brand-mark" src="/snmpdesk-icon.svg" alt="" />
        <span>SNMP<span class="brand-light">DESK</span></span>
      </a>
      <div class="topbar-right">
        <span class="environment-pill"><span class="status-dot"></span>本地测试工作区</span>
        <span class="version-tag">BETA · 0.1</span>
      </div>
      <div v-if="desktopWindow" class="window-controls" @dblclick.stop>
        <button class="window-control" type="button" title="最小化" aria-label="最小化" @click="minimiseWindow">
          <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.2 5.5h5.6" /></svg>
        </button>
        <button class="window-control" type="button" :title="windowMaximised ? '还原' : '最大化'" :aria-label="windowMaximised ? '还原' : '最大化'" @click="toggleMaximiseWindow">
          <svg v-if="windowMaximised" viewBox="0 0 10 10" aria-hidden="true"><path d="M3.1 3.1V2.2h4.7v4.7H6.9" /><rect x="2.2" y="3.1" width="4.7" height="4.7" /></svg>
          <svg v-else viewBox="0 0 10 10" aria-hidden="true"><rect x="2.2" y="2.2" width="5.6" height="5.6" /></svg>
        </button>
        <button class="window-control window-control-close" type="button" title="关闭" aria-label="关闭" @click="closeWindow">
          <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 2.5l5 5M7.5 2.5l-5 5" /></svg>
        </button>
      </div>
    </header>

    <main class="page-wrap">
      <section class="page-heading">
        <div>
          <div class="eyebrow"><span class="eyebrow-line"></span>NETWORK TOOLKIT / 01</div>
          <h1>SNMP 批量测试</h1>
          <p class="subtitle">对明确授权的设备执行 SNMP 查询，集中查看每个 OID 的返回结果。</p>
        </div>
        <div class="heading-badge"><span class="badge-icon">⌁</span><div><strong>安全范围</strong><small>仅测试手动指定的设备</small></div></div>
      </section>

      <section class="workspace-grid">
        <aside class="config-column">
          <div class="panel config-panel">
            <div class="panel-title-row">
              <div><span class="step-label">01 / CONFIGURE</span><h2>测试配置</h2></div>
              <span class="panel-icon">⚙</span>
            </div>

            <div class="config-storage-row">
              <span>目标、OID 列表与连接参数会自动保存在本机；community、口令、写入值和 Token 不会保存。</span>
              <button type="button" class="config-reset-button" @click="resetStoredConfig">恢复默认配置</button>
            </div>

            <label class="field-label" for="targets">目标设备 <span class="field-count">{{ targetPreview ?? hosts.length }} 台</span></label>
            <textarea id="targets" v-model="hostsText" class="input textarea targets-input" placeholder="每行一个 IP、主机名或 CIDR 地址段&#10;例如：192.0.2.10 / 192.0.2.0/28" spellcheck="false"></textarea>
            <div v-if="cidrRanges.length" class="cidr-preview"><span>⌗</span><div><strong>{{ cidrRanges.length }} 个地址段</strong><small>{{ formatCidrPreviewCount(targetPreview) }} · 执行前会要求确认</small></div></div>
            <div class="field-helper-row">
              <span>仅填写你有权限测试的目标；每个任务最多 {{ maxTargets.toLocaleString() }} 个地址</span>
              <button type="button" class="import-link import-link-button" :disabled="importing || busy" @click="importTargets">
                {{ importing ? '正在导入…' : '导入 CSV / XLSX / TXT' }}
              </button>
            </div>
            <div class="ping-row">
              <button type="button" class="ping-button" :disabled="pinging || busy || !hosts.length" @click="startPing">
                {{ pinging ? 'Ping 检测中…' : 'ICMP Ping 检测' }}
              </button>
              <button v-if="pinging" type="button" class="ping-cancel" @click="cancelPing">取消</button>
              <span class="ping-hint">用 ICMP Echo 判断目标是否可达（最多 {{ MAX_PING_TARGETS }} 台，超时 {{ pingTimeoutMs }} ms）</span>
            </div>
            <div v-if="pingNotice" class="ping-notice">{{ pingNotice }}</div>

            <div class="field-grid two-cols compact-gap">
              <div>
                <label class="field-label" for="version">SNMP 版本</label>
                <select id="version" v-model="version" class="input select-input">
                  <option value="1">SNMP v1</option><option value="2c">SNMP v2c</option><option value="3">SNMP v3</option>
                </select>
              </div>
              <div>
                <label class="field-label" for="port">UDP 端口</label>
                <input id="port" v-model.number="port" class="input" type="number" min="1" max="65535" />
              </div>
            </div>

            <div v-if="version !== '3'" class="field-block">
              <label class="field-label" for="community">Community</label>
              <div class="secret-input-row">
                <input id="community" v-model="community" class="input" :type="showCommunity ? 'text' : 'password'" autocomplete="new-password" placeholder="输入 community" />
                <button type="button" class="secret-toggle" :aria-pressed="showCommunity" @click="showCommunity = !showCommunity">{{ showCommunity ? '隐藏' : '显示' }}</button>
              </div>
              <p class="security-note"><span>!</span> v1/v2c 不加密，建议仅用于可信内网。</p>
            </div>

            <div v-else class="v3-box">
              <div class="field-grid two-cols">
                <div><label class="field-label" for="username">用户名</label><input id="username" v-model="username" class="input" autocomplete="off" /></div>
                <div><label class="field-label" for="security">安全级别</label><select id="security" v-model="securityLevel" class="input"><option value="authPriv">authPriv</option><option value="authNoPriv">authNoPriv</option><option value="noAuthNoPriv">noAuthNoPriv</option></select></div>
              </div>
              <template v-if="securityLevel !== 'noAuthNoPriv'">
                <div class="field-grid two-cols">
                  <div><label class="field-label" for="auth-protocol">认证算法</label><select id="auth-protocol" v-model="authProtocol" class="input"><option>SHA</option><option>SHA256</option><option>SHA384</option><option>SHA512</option><option>MD5</option></select></div>
                  <div><label class="field-label" for="auth-password">认证口令</label><input id="auth-password" v-model="authPassword" class="input" type="password" autocomplete="new-password" /></div>
                </div>
              </template>
              <div v-if="securityLevel === 'authPriv'" class="field-grid two-cols">
                <div><label class="field-label" for="priv-protocol">隐私算法</label><select id="priv-protocol" v-model="privProtocol" class="input"><option>AES</option><option>AES192</option><option>AES256</option><option>DES</option></select></div>
                <div><label class="field-label" for="priv-password">隐私口令</label><input id="priv-password" v-model="privPassword" class="input" type="password" autocomplete="new-password" /></div>
              </div>
              <p class="security-note secure"><span>✓</span> 凭据仅随当前请求发送，不写入任务结果。</p>
            </div>

            <div class="divider"></div>
            <div class="field-label oid-label-row">
              <span>OID 列表 <span class="field-count">{{ oids.length }} / {{ oidEntries.length }} 项已选</span></span>
              <span class="oid-label-actions">
                <button type="button" class="oid-picker-open" :disabled="!oidEntries.length" @click="openOidPicker"><span class="oid-picker-open-icon">▤</span>选择 OID</button>
                <label class="oid-check-all"><input type="checkbox" v-model="allOidsEnabled" :disabled="!oidEntries.length" /><span>全选</span></label>
              </span>
            </div>
            <div class="oid-list" id="oids">
              <div v-if="!oidEntries.length" class="oid-empty">还没有 OID。点击“添加 OID”手动填写，或导入 CSV / XLSX / MIB 文件。</div>
              <div v-for="group in groupedOidEntries" :key="`group-${group.name}`" class="oid-group">
                <button type="button" class="oid-group-header" :aria-expanded="!collapsedOidGroups.has(group.name)" @click="toggleOidGroup(group.name)">
                  <span class="oid-group-caret">{{ collapsedOidGroups.has(group.name) ? '▸' : '▾' }}</span>
                  <span class="oid-group-name">{{ group.name }}</span>
                  <span class="oid-group-count">{{ group.entries.length }} 项</span>
                </button>
                <template v-if="!collapsedOidGroups.has(group.name)">
                  <div v-for="entry in group.entries" :key="entry.id" class="oid-row" :class="{ disabled: !entry.enabled }">
                    <input v-model="entry.enabled" class="oid-enabled" type="checkbox" :aria-label="`启用 OID ${entry.oid || '(空)'}`" />
                    <div class="oid-fields">
                      <input v-model="entry.oid" class="input oid-value" :class="{ invalid: entry.oid.trim() && !isValidOid(entry.oid) }" placeholder="数字 OID，如 .1.3.6.1.2.1.1.1.0" spellcheck="false" @input="oidNotice = ''" />
                      <input v-model="entry.note" class="input oid-note" placeholder="备注：该 OID 的作用" spellcheck="false" />
                      <input v-model="entry.group" class="input oid-group-input" placeholder="分组（如 基础 / 华为）" spellcheck="false" @blur="updateGroupFromInput(entry)" @input="oidNotice = ''" />
                    </div>
                    <button type="button" class="oid-remove" title="删除该 OID" aria-label="删除该 OID" @click="removeOidRow(entry.id)">×</button>
                  </div>
                </template>
              </div>
            </div>
            <div class="oid-actions">
              <button type="button" class="oid-action-button" :disabled="busy" @click="addOidRow">+ 添加 OID</button>
              <button type="button" class="oid-action-button" :disabled="importingOids || busy" @click="importOids">{{ importingOids ? '正在导入…' : '导入 OID →' }}</button>
              <button type="button" class="oid-action-button" :disabled="importingMib || busy" @click="importMibs">{{ importingMib ? '正在解析…' : '导入 MIB →' }}</button>
              <button type="button" class="oid-action-button" :disabled="!oidEntries.length" @click="exportOidListCSV">导出 CSV</button>
              <button type="button" class="oid-action-button" :disabled="!oidEntries.length" @click="exportOidListExcel">导出 Excel</button>
            </div>
            <div class="field-grid two-cols compact-gap oid-import-group">
              <div>
                <label class="field-label" for="import-group">导入分组标签（可选）</label>
                <input id="import-group" v-model="importGroup" class="input" maxlength="64" placeholder="如：华为、接口；留空按文件内容" spellcheck="false" />
              </div>
              <div class="oid-group-hint">
                <span class="field-helper">导入或解析 MIB 时，若文件未提供分组列，则统一归入该分组。</span>
              </div>
            </div>
            <div v-if="oidNotice" class="oid-notice">{{ oidNotice }}</div>
            <div class="field-helper">仅勾选的 OID 参与本次测试（最多 30 个）；备注与分组只保存在本地页面，不随请求发送。分组：{{ oidGroupSummary || '暂无' }}。OID 导入支持列：OID、备注、启用、分组。</div>

            <div class="field-block operation-block">
              <label class="field-label">操作类型</label>
              <div class="segmented-control">
                <button type="button" :class="{ selected: operation === 'get' }" @click="operation = 'get'">GET</button>
                <button type="button" :class="{ selected: operation === 'getnext' }" @click="operation = 'getnext'">GET NEXT</button>
                <button type="button" :class="{ selected: operation === 'walk' }" @click="operation = 'walk'">WALK</button>
                <button type="button" :class="{ selected: operation === 'set' }" @click="operation = 'set'">SET</button>
              </div>
            </div>

            <div v-if="operation === 'set'" class="set-warning">
              <strong>高风险写操作</strong>
              <span>SET 仅限单目标、单 OID，执行前需确认，且不会自动重试。服务端当前{{ serverSetAllowed ? '已启用' : '未启用（需 SNMPTEST_ALLOW_SET=true）' }}。</span>
              <div class="field-grid two-cols">
                <div><label class="field-label" for="set-type">ASN.1 类型</label><select id="set-type" v-model="setType" class="input"><option>OctetString</option><option>Integer</option><option>ObjectIdentifier</option><option>IPAddress</option><option>Counter32</option><option>Gauge32</option><option>TimeTicks</option><option>Counter64</option></select></div>
                <div><label class="field-label" for="set-value">写入值</label><input id="set-value" v-model="setValue" class="input" autocomplete="off" /></div>
              </div>
            </div>

            <div class="divider"></div>
            <div class="panel-title-row tuning-heading"><div><span class="step-label">02 / PERFORMANCE</span><h2>性能参数</h2></div><span class="tuning-caption">有界并发</span></div>
            <div class="field-grid two-cols">
              <div><label class="field-label" for="concurrency">并发目标</label><input id="concurrency" v-model.number="concurrency" class="input" type="number" min="1" max="32" /></div>
              <div><label class="field-label" for="timeout">超时 (ms)</label><input id="timeout" v-model.number="timeoutMs" class="input" type="number" min="250" max="15000" step="250" /></div>
              <div><label class="field-label" for="retries">重试次数</label><input id="retries" v-model.number="retries" class="input" type="number" min="0" max="3" /></div>
              <div v-if="operation === 'walk'"><label class="field-label" for="walk-limit">单 OID 结果上限</label><input id="walk-limit" v-model.number="walkLimit" class="input" type="number" min="1" max="500" /></div>
            </div>
            <p class="safe-default"><span class="safe-check">✓</span> 默认并发 8 · 最大并发 32 · 结果数有上限</p>

            <div class="field-block token-block">
              <label class="field-label" for="api-token">Web API Token <span class="field-count">本机可留空</span></label>
              <input id="api-token" v-model="token" class="input" type="password" autocomplete="off" placeholder="远程 / Docker 部署时填写服务 token" />
              <p class="field-helper">只保存在当前浏览器标签页会话中；远程部署需通过 HTTPS 访问。</p>
            </div>

            <div v-if="errorMessage" class="error-banner" role="alert"><span>!</span>{{ errorMessage }}</div>
            <div class="action-row">
              <button v-if="!isRunning" class="primary-button" :disabled="busy" @click="runTest"><span class="play-icon">▶</span>{{ busy ? '正在启动…' : activeJobId ? '恢复任务' : operation === 'set' ? '确认写入' : '开始测试' }}</button>
              <button v-if="activeJobId" class="cancel-button" :disabled="busy" @click="cancelJob"><span class="stop-icon"></span>取消任务</button>
              <span class="action-hint">{{ targetPreview ?? hosts.length }} 个目标 · {{ oids.length }} 个 OID</span>
            </div>
          </div>
          <div class="security-footer"><span class="lock-icon">▣</span><span>不要将服务暴露到公网。远程部署请启用 token 并使用 HTTPS。</span></div>
        </aside>

        <section class="results-column">
          <div class="panel run-panel">
            <div class="run-heading">
              <div><span class="step-label">LIVE SESSION</span><h2>执行概览</h2></div>
              <div v-if="job" class="job-status" :class="`status-${job.status}`"><span class="status-dot"></span>{{ statusLabel(job.status) }}</div>
              <div v-else class="job-status status-idle"><span class="status-dot"></span>等待执行</div>
            </div>
            <div class="metrics-grid">
              <div class="metric-card"><span class="metric-label">目标设备</span><strong>{{ job?.total ?? hosts.length }}</strong><small>已完成 {{ job?.completed ?? 0 }}</small><span class="metric-mark mark-blue">↗</span></div>
              <div class="metric-card"><span class="metric-label">网络可达</span><strong :class="networkReachClass">{{ hasPingResults ? reachableTargetCount : '—' }}<span class="metric-total"> / {{ networkReachTotal }}</span></strong><small>{{ networkReachNote }}</small><span class="metric-mark mark-green">⇄</span></div>
              <div class="metric-card"><span class="metric-label">成功响应</span><strong class="metric-green">{{ job?.success ?? 0 }}</strong><small>有效 varbind</small><span class="metric-mark mark-green">✓</span></div>
              <div class="metric-card"><span class="metric-label">异常结果</span><strong class="metric-red">{{ job?.failed ?? 0 }}</strong><small>超时 / 协议错误</small><span class="metric-mark mark-red">!</span></div>
              <div class="metric-card"><span class="metric-label">已收集结果</span><strong>{{ results.length || job?.success || 0 }}</strong><small>当前任务</small><span class="metric-mark mark-violet">⌘</span></div>
            </div>
            <details v-if="targetSummaries.length" class="target-summary-panel">
              <summary>目标设备 ICMP 可达性与 SNMP 结果数 · {{ targetSummaries.length }} 台（ICMP 可达 {{ reachableTargetCount }} / 不通 {{ unreachableTargetCount }} / 未 Ping {{ uncheckedTargetCount }}）</summary>
              <p class="target-summary-note">网络是否可达只由 ICMP Ping 判定，SNMP 返回错误不会改变可达性结论。</p>
              <div class="target-summary-list">
                <div v-for="item in displayedTargets" :key="item.host" class="target-summary-row">
                  <span class="target-summary-address"><code>{{ item.host }}{{ item.port ? `:${item.port}` : '' }}</code><small v-if="item.version">SNMP {{ versionLabel(item.version) }}</small></span>
                  <span class="target-state" :class="`state-${item.state}`"><span class="status-dot"></span>{{ TARGET_STATE_LABELS[item.state] }}<template v-if="item.state === 'reachable' && item.rttMs !== undefined"> · {{ item.rttMs }} ms</template></span>
                  <span class="target-summary-counts">SNMP 结果 {{ item.resultCount }} 条 · 成功 {{ item.successCount }} · 异常 {{ item.errorCount }}</span>
                  <span v-if="item.pingError" class="target-summary-error" :title="item.pingError">{{ item.pingError }}</span>
                  <span v-else-if="item.lastError" class="target-summary-error" :title="item.lastError">{{ item.lastError }}</span>
                </div>
                <div v-if="targetSummaries.length > displayedTargets.length" class="target-summary-more">仅显示前 {{ displayedTargets.length }} 台，共 {{ targetSummaries.length }} 台。</div>
              </div>
            </details>
            <div class="progress-section">
              <div class="progress-label"><span>批量任务进度</span><strong>{{ progress }}%</strong></div>
              <div class="progress-track"><div class="progress-value" :style="{ width: `${progress}%` }"></div></div>
              <div class="progress-caption"><span>{{ job?.completed ?? 0 }} / {{ job?.total ?? 0 }} 个目标完成</span><span v-if="job?.truncated" class="truncated-note">已达到结果容量上限，结果可能不完整</span><span v-else>配置并发 {{ concurrency }}</span></div>
            </div>
          </div>

          <div class="panel trap-panel">
            <div class="trap-heading"><div><span class="step-label">EVENT RECEIVER / v1 · v2c</span><h2>Trap / Inform 接收</h2></div><span class="job-status" :class="trapStatus.running ? 'status-completed' : 'status-idle'"><span class="status-dot"></span>{{ trapStatus.running ? `监听中 · ${trapStatus.bind}` : '已停止' }}</span></div>
            <p class="trap-notice">仅接收 v1/v2c，community 必须匹配且不会保存或回显（协议本身明文）；SNMPv3 Trap 尚未开放。仅在可信网络绑定所需网卡；端口 162 需映射到高位端口，不自动修改防火墙。</p>
            <div class="trap-controls">
              <label><span>绑定 IP:端口</span><input v-model="trapBind" class="input" :disabled="trapStatus.running || trapBusy" placeholder="0.0.0.0:1162" /></label>
              <label><span>预共享 community</span><input v-model="trapCommunity" class="input" type="password" autocomplete="new-password" :disabled="trapStatus.running || trapBusy" /></label>
              <button v-if="!trapStatus.running" class="primary-button" :disabled="trapBusy" @click="startTraps">{{ trapBusy ? '启动中…' : '启动接收' }}</button>
              <button v-else class="cancel-button" :disabled="trapBusy" @click="stopTraps">停止</button>
              <button class="clear-button" :disabled="trapBusy || !trapEvents.length" @click="clearTraps">清空事件</button>
            </div>
            <p v-if="trapStatus.error" class="trap-error" role="alert">{{ trapStatus.error }}</p>
            <div class="trap-summary"><span>最近 {{ trapEvents.length }} 条 / {{ trapStatus.count }} 条累计</span><span v-if="trapStatus.dropped">队列已丢弃 {{ trapStatus.dropped }} 条</span></div>
            <div v-if="trapEvents.length" class="trap-event-list">
              <article v-for="event in [...trapEvents].reverse().slice(0, 20)" :key="event.id" class="trap-event">
                <div class="trap-event-meta"><strong>{{ event.source }}</strong><span>{{ event.version }} · {{ event.pduType }}</span><time>{{ new Date(event.receivedAt).toLocaleTimeString('zh-CN', { hour12: false }) }}</time></div>
                <div v-for="variable in event.variables" :key="variable.oid" class="trap-variable"><code>{{ variable.oid }}</code><span>{{ variable.type }} · {{ variable.value }}</span></div>
              </article>
            </div>
            <p v-else class="trap-empty">尚未收到 Trap / Inform。绑定非 loopback 地址时，请确认网络边界和操作系统防火墙规则。</p>
          </div>

          <div class="panel results-panel">
            <div class="results-toolbar">
              <div><span class="step-label">RESULT STREAM</span><h2>测试结果 <span class="result-count">{{ results.length }}</span></h2></div>
              <div class="toolbar-actions">
                <label class="search-box"><span>⌕</span><input v-model="filterText" type="search" placeholder="筛选目标 / OID / 值" /></label>
                <button class="icon-button" @click="loadHistory">◷<span>历史</span></button>
                <select v-if="historyItems.length" v-model="selectedHistory" class="history-select" aria-label="选择历史任务"><option value="">选择任务</option><option v-for="item in historyItems" :key="item.id" :value="item.id">{{ new Date(item.createdAt).toLocaleString('zh-CN') }} · {{ item.success }} 成功 / {{ item.failed }} 异常</option></select>
                <button v-if="selectedHistory" class="icon-button" @click="openHistory">打开</button>
                <button v-if="selectedHistory" class="clear-button" @click="deleteHistory">删历史</button>
                <button class="icon-button" :disabled="!results.length" title="导出 CSV" @click="exportCSV">⇩<span>导出</span></button>
                <button class="icon-button" :disabled="!results.length" title="导出 Excel" @click="exportExcel">▦<span>Excel</span></button>
                <button class="clear-button" :disabled="!results.length" @click="clearResults">清空</button>
              </div>
            </div>
            <details v-if="auditEntries.length" class="audit-panel">
              <summary>SET 操作审计 · {{ auditEntries.length }} 条（不保存写入值或凭据）</summary>
              <div v-for="entry in auditEntries" :key="`${entry.action}-${entry.createdAt}`" class="audit-row">
                <span>{{ entry.status === 'success' ? '已执行' : entry.status === 'pending' ? '结果待核查' : '失败' }}</span>
                <code>{{ entry.target }} · {{ entry.oid }}</code>
                <span>{{ entry.valueType }} · {{ new Date(entry.createdAt).toLocaleString('zh-CN') }}</span>
                <span>写入值不记录</span>
              </div>
            </details>
            <div class="table-wrap">
              <table>
                <thead><tr><th>目标设备</th><th>OID</th><th>类型 / 返回值</th><th>耗时</th><th><button type="button" class="sort-header" :class="{ active: statusSort !== 'none' }" :title="statusSortLabel() + '，点击切换'" :aria-label="statusSortLabel() + '，点击切换排序'" @click="cycleStatusSort">状态<span class="sort-indicator">{{ statusSort === 'success' ? '↑' : statusSort === 'error' ? '↓' : '↕' }}</span></button></th></tr></thead>
                <tbody v-if="pagedResults.length">
                  <tr v-for="(row, index) in pagedResults" :key="`${row.target}-${row.oid}-${resultPage.start + index}`">
                    <td><span class="target-name"><span class="device-dot"></span>{{ row.target }}</span><small class="table-sub">SNMP {{ versionLabel(row.version) }}</small></td>
                    <td><code class="oid-cell">{{ row.oid }}</code><small v-if="oidNote(row.oid)" class="table-sub oid-note-cell">{{ oidNote(row.oid) }}</small><small class="table-sub">{{ row.operation.toUpperCase() }} · {{ formatTime(row.time) }}</small></td>
                    <td><span v-if="row.status === 'success'" class="value-type">{{ row.type }}</span><span v-if="row.status === 'success'" class="result-value">{{ row.value }}</span><span v-else class="error-value">{{ row.error }}</span></td>
                    <td><span class="elapsed">{{ row.elapsedMs }} ms</span></td>
                    <td><span class="result-status" :class="row.status"><span class="status-dot"></span>{{ row.status === 'success' ? '成功' : '错误' }}</span></td>
                  </tr>
                </tbody>
                <tbody v-else>
                  <tr><td colspan="5"><div class="empty-state"><div class="empty-graphic"><span></span><span></span><span></span></div><strong>{{ results.length && filterText ? '没有匹配的结果' : '暂无测试结果' }}</strong><p>{{ results.length && filterText ? '尝试更换筛选关键词。' : '配置设备和 OID 后，点击“开始测试”查看实时结果。' }}</p><span class="empty-tip">支持 v1 · v2c · v3 查询</span></div></td></tr>
                </tbody>
              </table>
            </div>
            <div v-if="visibleResults.length" class="pagination-bar">
              <div class="page-size-control">
                <span>每页</span>
                <select v-model="pageSizeMode" class="page-size-select" aria-label="每页显示条数">
                  <option value="10">10</option>
                  <option value="50">50</option>
                  <option value="100">100</option>
                  <option value="custom">自定义</option>
                </select>
                <input v-if="pageSizeMode === 'custom'" v-model.number="customPageSize" class="input custom-page-size" type="number" min="1" max="1000" aria-label="自定义每页条数" />
                <span v-if="pageSizeMode === 'custom'">条</span>
              </div>
              <div class="page-controls">
                <button type="button" class="page-button" :disabled="resultPage.page <= 1" @click="goToPage(resultPage.page - 1)">‹ 上一页</button>
                <span class="page-indicator">第 <strong>{{ resultPage.page }}</strong> / {{ resultPage.pageCount }} 页</span>
                <button type="button" class="page-button" :disabled="resultPage.page >= resultPage.pageCount" @click="goToPage(resultPage.page + 1)">下一页 ›</button>
              </div>
              <span class="page-range">第 {{ resultPage.total ? resultPage.start + 1 : 0 }}–{{ resultPage.end }} 条 / 共 {{ resultPage.total }} 条</span>
            </div>
            <div class="table-footer"><span>结果最多保留 20,000 条 / 当前任务</span><span v-if="job">任务 ID <code>{{ job.id.slice(0, 12) }}</code></span><span v-else>SNMP Desk · 本地优先</span></div>
          </div>

          <footer class="page-footer"><span>SNMP DESK <span>·</span> 设备诊断工具</span><span>测试结果以设备实际响应为准</span></footer>
        </section>
      </section>
    </main>

    <div v-if="oidPickerOpen" class="oid-picker-backdrop" role="dialog" aria-modal="true" aria-label="选择要测试的 OID" @click.self="closeOidPicker">
      <div class="oid-picker-dialog">
        <header class="oid-picker-header">
          <div>
            <span class="step-label">OID SELECTOR</span>
            <h2>选择要测试的 OID</h2>
          </div>
          <button type="button" class="oid-picker-close" aria-label="关闭" @click="closeOidPicker">×</button>
        </header>
        <div class="oid-picker-toolbar">
          <label class="search-box oid-picker-search"><span>⌕</span><input v-model="oidPickerSearch" type="search" placeholder="搜索 OID、备注或分组" /></label>
          <select v-model="oidPickerGroup" class="input oid-picker-group" aria-label="按分组筛选">
            <option value="">全部分组</option>
            <option v-for="name in oidGroupNames" :key="name" :value="name">{{ name }}</option>
            <option v-if="hasUngroupedOids" value="__ungrouped__">未分组</option>
          </select>
          <button type="button" class="icon-button" @click="selectAllFilteredPickerEntries">全选当前筛选</button>
          <button type="button" class="icon-button" @click="clearPickerSelection">清空选择</button>
          <span class="oid-picker-count">已选 {{ oidPickerSelectedCount }} / {{ oidEntries.length }}</span>
        </div>
        <div class="oid-picker-list">
          <div v-if="!oidPickerPagedEntries.length" class="oid-picker-empty">没有匹配的 OID。</div>
          <label v-for="entry in oidPickerPagedEntries" :key="entry.id" class="oid-picker-row" :class="{ selected: oidPickerSelection.has(entry.id) }">
            <input type="checkbox" :checked="oidPickerSelection.has(entry.id)" @change="toggleOidPickerEntry(entry.id)" />
            <code>{{ entry.oid || '(空)' }}</code>
            <span v-if="entry.note">{{ entry.note }}</span>
            <span v-if="entry.group" class="oid-picker-group-tag">{{ entry.group }}</span>
          </label>
        </div>
        <footer class="oid-picker-footer">
          <div class="page-controls">
            <button type="button" class="page-button" :disabled="oidPickerPage <= 1" @click="moveOidPickerPage(-1)">‹ 上一页</button>
            <span class="page-indicator">第 <strong>{{ oidPickerPage }}</strong> / {{ oidPickerPageCount }} 页</span>
            <button type="button" class="page-button" :disabled="oidPickerPage >= oidPickerPageCount" @click="moveOidPickerPage(1)">下一页 ›</button>
          </div>
          <span class="page-range">{{ oidPickerRangeText }}</span>
          <div class="oid-picker-actions">
            <button type="button" class="clear-button" @click="closeOidPicker">取消</button>
            <button type="button" class="primary-button" @click="confirmOidPicker">应用选择</button>
          </div>
        </footer>
      </div>
    </div>
  </div>
</template>
