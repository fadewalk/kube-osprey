import { describe, expect, it } from 'vitest'

import { objectsToCSV } from './csv-export'

describe('objectsToCSV', () => {
  it('returns an empty string when there are no rows', () => {
    expect(objectsToCSV([])).toBe('')
  })

  it('flattens nested objects into dotted headers', () => {
    const csv = objectsToCSV([
      {
        metadata: { name: 'web', namespace: 'prod' },
        status: { phase: 'Running' },
      },
    ])
    const lines = csv.split('\r\n')
    expect(lines[0]).toBe('metadata.name,metadata.namespace,status.phase')
    expect(lines[1]).toBe('web,prod,Running')
  })

  it('quotes cells containing commas or quotes', () => {
    const csv = objectsToCSV([
      { metadata: { name: 'web,api' }, note: 'say "hi"' },
    ])
    const lines = csv.split('\r\n')
    expect(lines[1]).toBe('"web,api","say ""hi"""')
  })

  it('serialises arrays and deep objects as JSON', () => {
    const csv = objectsToCSV([
      { spec: { ports: [{ port: 80 }, { port: 443 }] } },
    ])
    const lines = csv.split('\r\n')
    expect(lines[0]).toBe('spec.ports')
    expect(lines[1]).toBe('"[{""port"":80},{""port"":443}]"')
  })
})
