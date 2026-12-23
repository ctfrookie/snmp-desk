import { describe, expect, it } from 'vitest'
import { parseMib, parseMibTexts } from './mibParser'

const SAMPLE = `
SAMPLE-MIB DEFINITIONS ::= BEGIN

IMPORTS
    MODULE-IDENTITY, OBJECT-TYPE, Integer32, enterprises
        FROM SNMPv2-SMI
    DisplayString
        FROM SNMPv2-TC;

sampleMIB MODULE-IDENTITY
    LAST-UPDATED "202401010000Z"
    ORGANIZATION "Example"
    DESCRIPTION "Sample module"
    ::= { enterprises 9999 }

sampleObjects OBJECT IDENTIFIER ::= { sampleMIB 1 }

sysDescrLike OBJECT-TYPE
    SYNTAX DisplayString (SIZE (0..255))
    MAX-ACCESS read-only
    STATUS current
    DESCRIPTION
        "A textual description of the entity.
         This value should include the full name and version."
    ::= { sampleObjects 1 }

-- a comment containing "quotes" and braces {
sampleCounter OBJECT-TYPE
    SYNTAX Integer32
    MAX-ACCESS read-only
    STATUS current
    DESCRIPTION "Number of requests received"
    ::= { sampleObjects 2 }

nestedGroup OBJECT IDENTIFIER ::= { sampleObjects 3 }

nestedValue OBJECT-TYPE
    SYNTAX Integer32
    MAX-ACCESS read-write
    STATUS current
    DESCRIPTION "Nested value without description on parent"
    ::= { nestedGroup 7 }
END
`

describe('parseMib', () => {
  it('resolves OBJECT-TYPE OIDs through symbolic parent chains', () => {
    const entries = parseMib(SAMPLE)
    expect(entries).toEqual([
      { name: 'sysDescrLike', oid: '.1.3.6.1.4.1.9999.1.1', note: 'sysDescrLike: A textual description of the entity. This value should include the full name and version.' },
      { name: 'sampleCounter', oid: '.1.3.6.1.4.1.9999.1.2', note: 'sampleCounter: Number of requests received' },
      { name: 'nestedValue', oid: '.1.3.6.1.4.1.9999.1.3.7', note: 'nestedValue: Nested value without description on parent' },
    ])
  })

  it('only emits OBJECT-TYPE definitions, not module or group nodes', () => {
    const entries = parseMib(`
      FOO DEFINITIONS ::= BEGIN
      fooRoot MODULE-IDENTITY DESCRIPTION "root" ::= { enterprises 42 }
      fooBranch OBJECT IDENTIFIER ::= { fooRoot 2 }
      fooScalar OBJECT-TYPE SYNTAX Integer32 DESCRIPTION "scalar" ::= { fooBranch 1 }
      fooTrap NOTIFICATION-TYPE DESCRIPTION "trap" ::= { fooBranch 2 }
      END
    `)
    expect(entries).toHaveLength(1)
    expect(entries[0].oid).toBe('.1.3.6.1.4.1.42.2.1')
  })

  it('resolves SMIv1 style named-number arc lists and shared imports across files', () => {
    const base = `
      BASE-MIB DEFINITIONS ::= BEGIN
      vendorRoot OBJECT IDENTIFIER ::= { iso org(3) dod(6) 1 4 1 77 }
      END
    `
    const child = `
      CHILD-MIB DEFINITIONS ::= BEGIN
      IMPORT vendorRoot FROM BASE-MIB;
      childTable OBJECT-TYPE SYNTAX Integer32 DESCRIPTION "child table" ::= { vendorRoot 5 }
      END
    `
    const entries = parseMibTexts([base, child])
    expect(entries).toEqual([{ name: 'childTable', oid: '.1.3.6.1.4.1.77.5', note: 'childTable: child table' }])
  })

  it('skips unresolved definitions and tolerates malformed text', () => {
    expect(parseMib('not a mib at all')).toEqual([])
    expect(parseMib('broken OBJECT-TYPE DESCRIPTION "x" ::= { missingParent 1 }')).toEqual([])
    expect(parseMib('foo OBJECT-TYPE DESCRIPTION "no parent" ::= { ')).toEqual([])
  })

  it('truncates very long descriptions', () => {
    const long = 'x'.repeat(500)
    const entries = parseMib(`foo OBJECT-TYPE DESCRIPTION "${long}" ::= { enterprises 1 }`)
    expect(entries[0].note.length).toBeLessThanOrEqual(320)
  })
})
