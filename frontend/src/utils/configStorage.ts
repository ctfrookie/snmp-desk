import type { OidEntry } from './oidList'

export const CONFIG_STORAGE_KEY = 'snmpdesk-config-v1'
export const CONFIG_SCHEMA_VERSION = 1

export type ConfigVersion = '1' | '2c' | '3'
export type ConfigOperation = 'get' | 'getnext' | 'walk' | 'set'
export type PageSizeMode = '10' | '50' | '100' | 'custom'
export type SecurityLevel = 'authPriv' | 'authNoPriv' | 'noAuthNoPriv'

export type StoredConfig = {
  schemaVersion: number
  hostsText: string
  oidEntries: OidEntry[]
  version: ConfigVersion
  operation: ConfigOperation
  port: number
  concurrency: number
  timeoutMs: number
  retries: number
  walkLimit: number
  username: string
  securityLevel: SecurityLevel
  authProtocol: string
  privProtocol: string
  setType: string
  trapBind: string
  pageSizeMode: PageSizeMode
  customPageSize: number
}

export type ConfigStorageLike = {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem(key: string): void
}

const VERSIONS: readonly ConfigVersion[] = ['1', '2c', '3']
const OPERATIONS: readonly ConfigOperation[] = ['get', 'getnext', 'walk', 'set']
const PAGE_SIZE_MODES: readonly PageSizeMode[] = ['10', '50', '100', 'custom']
const SECURITY_LEVELS: readonly SecurityLevel[] = ['authPriv', 'authNoPriv', 'noAuthNoPriv']
const AUTH_PROTOCOLS: readonly string[] = ['SHA', 'SHA256', 'SHA384', 'SHA512', 'MD5']
const PRIV_PROTOCOLS: readonly string[] = ['AES', 'AES192', 'AES256', 'DES']
const SET_TYPES: readonly string[] = ['OctetString', 'Integer', 'ObjectIdentifier', 'IPAddress', 'Counter32', 'Gauge32', 'TimeTicks', 'Counter64']

const MAX_HOSTS_TEXT_LENGTH = 4_000_000
const MAX_OID_ENTRIES = 5000
const MAX_OID_LENGTH = 256
const MAX_NOTE_LENGTH = 256
const MAX_GROUP_LENGTH = 64
const MAX_FIELD_LENGTH = 128

const DEFAULT_OID_ENTRIES: readonly OidEntry[] = [
  { oid: '.1.3.6.1.2.1.1.1.0', note: 'sysDescr · 系统描述', enabled: true, group: '基础' },
  { oid: '.1.3.6.1.2.1.1.5.0', note: 'sysName · 设备名称', enabled: true, group: '基础' },
]

export function createDefaultConfig(): StoredConfig {
  return {
    schemaVersion: CONFIG_SCHEMA_VERSION,
    hostsText: '',
    oidEntries: DEFAULT_OID_ENTRIES.map((entry) => ({ ...entry })),
    version: '2c',
    operation: 'get',
    port: 161,
    concurrency: 8,
    timeoutMs: 2000,
    retries: 1,
    walkLimit: 100,
    username: '',
    securityLevel: 'authPriv',
    authProtocol: 'SHA',
    privProtocol: 'AES',
    setType: 'OctetString',
    trapBind: '0.0.0.0:1162',
    pageSizeMode: '50',
    customPageSize: 20,
  }
}

function stringValue(value: unknown, fallback: string, maxLength: number) {
  return typeof value === 'string' ? value.slice(0, maxLength) : fallback
}

function numberValue(value: unknown, min: number, max: number, fallback: number) {
  const number = typeof value === 'number' ? value : Number(value)
  if (!Number.isFinite(number)) return fallback
  return Math.min(max, Math.max(min, Math.round(number)))
}

function oneOf<T extends string>(value: unknown, allowed: readonly T[], fallback: T): T {
  return typeof value === 'string' && (allowed as readonly string[]).includes(value) ? (value as T) : fallback
}

function sanitizeOidEntries(value: unknown, fallback: OidEntry[]): OidEntry[] {
  if (!Array.isArray(value)) return fallback
  const entries: OidEntry[] = []
  for (const item of value.slice(0, MAX_OID_ENTRIES)) {
    if (!item || typeof item !== 'object') continue
    const record = item as Record<string, unknown>
    const oid = stringValue(record.oid, '', MAX_OID_LENGTH).trim()
    const note = stringValue(record.note, '', MAX_NOTE_LENGTH).trim()
    const group = stringValue(record.group, '', MAX_GROUP_LENGTH).trim()
    const enabled = typeof record.enabled === 'boolean' ? record.enabled : true
    if (!oid && !note) continue
    entries.push({ oid, note, enabled, group })
  }
  return entries
}

export function parseStoredConfig(raw: unknown): StoredConfig | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const record = raw as Record<string, unknown>
  if (record.schemaVersion !== CONFIG_SCHEMA_VERSION) return undefined
  const defaults = createDefaultConfig()
  return {
    schemaVersion: CONFIG_SCHEMA_VERSION,
    hostsText: stringValue(record.hostsText, defaults.hostsText, MAX_HOSTS_TEXT_LENGTH),
    oidEntries: sanitizeOidEntries(record.oidEntries, defaults.oidEntries),
    version: oneOf(record.version, VERSIONS, defaults.version),
    operation: oneOf(record.operation, OPERATIONS, defaults.operation),
    port: numberValue(record.port, 1, 65535, defaults.port),
    concurrency: numberValue(record.concurrency, 1, 32, defaults.concurrency),
    timeoutMs: numberValue(record.timeoutMs, 250, 15000, defaults.timeoutMs),
    retries: numberValue(record.retries, 0, 3, defaults.retries),
    walkLimit: numberValue(record.walkLimit, 1, 500, defaults.walkLimit),
    username: stringValue(record.username, defaults.username, MAX_FIELD_LENGTH),
    securityLevel: oneOf(record.securityLevel, SECURITY_LEVELS, defaults.securityLevel),
    authProtocol: oneOf(record.authProtocol, AUTH_PROTOCOLS, defaults.authProtocol),
    privProtocol: oneOf(record.privProtocol, PRIV_PROTOCOLS, defaults.privProtocol),
    setType: oneOf(record.setType, SET_TYPES, defaults.setType),
    trapBind: stringValue(record.trapBind, defaults.trapBind, MAX_FIELD_LENGTH),
    pageSizeMode: oneOf(record.pageSizeMode, PAGE_SIZE_MODES, defaults.pageSizeMode),
    customPageSize: numberValue(record.customPageSize, 1, 1000, defaults.customPageSize),
  }
}

function browserStorage(): ConfigStorageLike | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage
  } catch {
    return undefined
  }
}

export function loadStoredConfig(storage: ConfigStorageLike | undefined = browserStorage()): StoredConfig | undefined {
  if (!storage) return undefined
  try {
    const raw = storage.getItem(CONFIG_STORAGE_KEY)
    if (!raw) return undefined
    return parseStoredConfig(JSON.parse(raw))
  } catch {
    return undefined
  }
}

export function saveStoredConfig(config: StoredConfig, storage: ConfigStorageLike | undefined = browserStorage()): boolean {
  if (!storage) return false
  try {
    storage.setItem(CONFIG_STORAGE_KEY, JSON.stringify({ ...config, schemaVersion: CONFIG_SCHEMA_VERSION }))
    return true
  } catch {
    return false
  }
}

export function clearStoredConfig(storage: ConfigStorageLike | undefined = browserStorage()): void {
  if (!storage) return
  try {
    storage.removeItem(CONFIG_STORAGE_KEY)
  } catch {
    // Ignore storage errors so resetting the form still works.
  }
}
