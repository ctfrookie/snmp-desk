import { describe, expect, it } from 'vitest'
import {
  CONFIG_SCHEMA_VERSION,
  CONFIG_STORAGE_KEY,
  clearStoredConfig,
  createDefaultConfig,
  loadStoredConfig,
  parseStoredConfig,
  saveStoredConfig,
  type ConfigStorageLike,
} from './configStorage'

function memoryStorage(initial?: Record<string, string>) {
  const data = new Map(Object.entries(initial ?? {}))
  const storage: ConfigStorageLike = {
    getItem: (key) => data.get(key) ?? null,
    setItem: (key, value) => { data.set(key, value) },
    removeItem: (key) => { data.delete(key) },
  }
  return { data, storage }
}

describe('configStorage', () => {
  it('creates independent default configs', () => {
    const first = createDefaultConfig()
    const second = createDefaultConfig()
    expect(first.schemaVersion).toBe(CONFIG_SCHEMA_VERSION)
    expect(first.oidEntries).toHaveLength(2)
    first.oidEntries[0].enabled = false
    expect(second.oidEntries[0].enabled).toBe(true)
  })

  it('rejects missing, invalid or unknown schema configs', () => {
    expect(parseStoredConfig(null)).toBeUndefined()
    expect(parseStoredConfig('config')).toBeUndefined()
    expect(parseStoredConfig({ schemaVersion: 99 })).toBeUndefined()
  })

  it('sanitizes values and never keeps credentials', () => {
    const parsed = parseStoredConfig({
      schemaVersion: CONFIG_SCHEMA_VERSION,
      hostsText: '192.0.2.1\n192.0.2.2',
      oidEntries: [
        { oid: ' .1.3.6.1.2.1.1.1.0 ', note: ' sysDescr ', enabled: false },
        { oid: 42 },
      ],
      version: '3',
      operation: 'walk',
      port: 99999,
      concurrency: 0,
      timeoutMs: 10,
      retries: 9,
      walkLimit: 1000,
      username: 'monitor',
      securityLevel: 'authNoPriv',
      authProtocol: 'MD5',
      privProtocol: 'AES256',
      setType: 'Integer',
      trapBind: '127.0.0.1:1162',
      pageSizeMode: 'custom',
      customPageSize: 250,
      community: 'public',
      authPassword: 'secret-password',
      privPassword: 'secret-priv',
      setValue: 'secret-value',
      token: 'secret-token',
    })

    expect(parsed).toBeDefined()
    expect(parsed?.hostsText).toBe('192.0.2.1\n192.0.2.2')
    expect(parsed?.oidEntries).toEqual([{ oid: '.1.3.6.1.2.1.1.1.0', note: 'sysDescr', enabled: false, group: '' }])
    expect(parsed?.version).toBe('3')
    expect(parsed?.operation).toBe('walk')
    expect(parsed?.port).toBe(65535)
    expect(parsed?.concurrency).toBe(1)
    expect(parsed?.timeoutMs).toBe(250)
    expect(parsed?.retries).toBe(3)
    expect(parsed?.walkLimit).toBe(500)
    expect(parsed?.username).toBe('monitor')
    expect(parsed?.securityLevel).toBe('authNoPriv')
    expect(parsed?.authProtocol).toBe('MD5')
    expect(parsed?.privProtocol).toBe('AES256')
    expect(parsed?.pageSizeMode).toBe('custom')
    expect(parsed?.customPageSize).toBe(250)
    expect(parsed).not.toHaveProperty('community')
    expect(parsed).not.toHaveProperty('authPassword')
    expect(parsed).not.toHaveProperty('privPassword')
    expect(parsed).not.toHaveProperty('setValue')
    expect(parsed).not.toHaveProperty('token')
  })

  it('falls back to defaults for invalid fields', () => {
    const parsed = parseStoredConfig({
      schemaVersion: CONFIG_SCHEMA_VERSION,
      version: '4',
      operation: 'delete',
      securityLevel: 'unknown',
      authProtocol: 'NONE',
      pageSizeMode: '999',
    })
    expect(parsed?.version).toBe('2c')
    expect(parsed?.operation).toBe('get')
    expect(parsed?.securityLevel).toBe('authPriv')
    expect(parsed?.authProtocol).toBe('SHA')
    expect(parsed?.pageSizeMode).toBe('50')
  })

  it('saves, loads and clears config', () => {
    const { data, storage } = memoryStorage()
    const config = createDefaultConfig()
    config.hostsText = '192.0.2.10'

    expect(saveStoredConfig(config, storage)).toBe(true)
    expect(data.has(CONFIG_STORAGE_KEY)).toBe(true)
    expect(loadStoredConfig(storage)?.hostsText).toBe('192.0.2.10')

    clearStoredConfig(storage)
    expect(loadStoredConfig(storage)).toBeUndefined()
  })

  it('ignores corrupted data and reports save failures', () => {
    const { storage } = memoryStorage({ [CONFIG_STORAGE_KEY]: '{' })
    expect(loadStoredConfig(storage)).toBeUndefined()

    const failing: ConfigStorageLike = {
      getItem: () => null,
      setItem: () => { throw new Error('quota exceeded') },
      removeItem: () => {},
    }
    expect(saveStoredConfig(createDefaultConfig(), failing)).toBe(false)
  })
})
