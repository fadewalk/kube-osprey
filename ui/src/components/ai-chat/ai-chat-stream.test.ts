import { describe, expect, it } from 'vitest'

import { parseToolChangePlanMeta, readAIChatSSEStream } from './ai-chat-stream'

function sseResponse(chunks: string[]): Response {
  const encoder = new TextEncoder()
  let index = 0
  const reader = {
    read: async () => {
      if (index < chunks.length) {
        return { done: false, value: encoder.encode(chunks[index++]) }
      }
      return { done: true, value: undefined }
    },
  }
  return { body: { getReader: () => reader } } as unknown as Response
}

describe('parseToolChangePlanMeta', () => {
  it('returns the full meta for a valid complete payload', () => {
    expect(
      parseToolChangePlanMeta({
        id: 42,
        url: '  /changeplans/42  ',
        description: 'Release idle GPU cards',
        status: 'PENDING',
        dangerLevel: 'HIGH',
        riskLevel: 'critical',
        affectedGpuCount: 8,
        namespaces: ['default', 'training', '', '   ', 42],
      })
    ).toEqual({
      id: 42,
      url: '/changeplans/42',
      description: 'Release idle GPU cards',
      status: 'PENDING',
      dangerLevel: 'HIGH',
      riskLevel: 'critical',
      affectedGpuCount: 8,
      namespaces: ['default', 'training'],
    })
  })

  it('accepts a numeric id passed as a string', () => {
    expect(
      parseToolChangePlanMeta({ id: '42', url: '/changeplans/42' })
    ).toMatchObject({ id: 42, url: '/changeplans/42' })
  })

  it('defaults missing optional fields', () => {
    expect(parseToolChangePlanMeta({ id: 7, url: '/changeplans/7' })).toEqual({
      id: 7,
      description: '',
      status: '',
      dangerLevel: '',
      riskLevel: undefined,
      affectedGpuCount: undefined,
      namespaces: undefined,
      url: '/changeplans/7',
    })
  })

  it('drops blank risk levels, empty namespace lists and unusable gpu counts', () => {
    expect(
      parseToolChangePlanMeta({
        id: 7,
        url: '/changeplans/7',
        riskLevel: '   ',
        affectedGpuCount: 'many',
        namespaces: [''],
      })
    ).toEqual({
      id: 7,
      description: '',
      status: '',
      dangerLevel: '',
      riskLevel: undefined,
      affectedGpuCount: undefined,
      namespaces: undefined,
      url: '/changeplans/7',
    })
  })

  it('rejects non-positive or invalid ids', () => {
    expect(
      parseToolChangePlanMeta({ id: 0, url: '/changeplans/0' })
    ).toBeUndefined()
    expect(
      parseToolChangePlanMeta({ id: -5, url: '/changeplans/0' })
    ).toBeUndefined()
    expect(
      parseToolChangePlanMeta({ id: 'abc', url: '/changeplans' })
    ).toBeUndefined()
    expect(parseToolChangePlanMeta({ url: '/changeplans/42' })).toBeUndefined()
  })

  it('rejects phishing-style external urls', () => {
    expect(
      parseToolChangePlanMeta({
        id: 42,
        url: 'https://evil.example.com/changeplans/42',
      })
    ).toBeUndefined()
    expect(
      parseToolChangePlanMeta({ id: 42, url: 'changeplans/42' })
    ).toBeUndefined()
    expect(parseToolChangePlanMeta({ id: 42, url: '   ' })).toBeUndefined()
  })

  it('returns undefined for non-object payloads', () => {
    expect(parseToolChangePlanMeta(null)).toBeUndefined()
    expect(parseToolChangePlanMeta(undefined)).toBeUndefined()
    expect(parseToolChangePlanMeta('42')).toBeUndefined()
    expect(parseToolChangePlanMeta(42)).toBeUndefined()
    expect(parseToolChangePlanMeta(true)).toBeUndefined()
  })
})

describe('readAIChatSSEStream', () => {
  it('parses a tool_result SSE event carrying a change plan', async () => {
    const events: Array<{ type: string; data: Record<string, unknown> }> = []
    const payload = {
      tool_result: {
        tool_call_id: 'call_1',
        tool_name: 'gpu_release_idle_cards',
        content: 'created change plan 42',
        changePlan: {
          id: 42,
          url: '/changeplans/42',
          description: 'Release idle GPU cards',
          status: 'PENDING',
          dangerLevel: 'HIGH',
          riskLevel: 'critical',
          affectedGpuCount: 8,
          namespaces: ['default', 'training'],
        },
      },
    }

    const streamError = await readAIChatSSEStream(
      sseResponse([
        'event: tool_result\n',
        `data: ${JSON.stringify(payload)}\n`,
        '\n',
      ]),
      (type, data) => {
        events.push({ type, data })
      }
    )

    expect(streamError).toBeNull()
    expect(events).toHaveLength(1)
    expect(events[0].type).toBe('tool_result')
    expect(
      parseToolChangePlanMeta(
        (events[0].data.tool_result as { changePlan?: unknown }).changePlan
      )
    ).toEqual(payload.tool_result.changePlan)
  })

  it('reassembles events split across chunk boundaries', async () => {
    const events: Array<{ type: string; data: Record<string, unknown> }> = []

    await readAIChatSSEStream(
      sseResponse([
        'event: tool_result\nda',
        'ta: {"tool_result":{"tool_call_id":"call_2",\n',
        'data: "tool_name":"gpu_restart_node","content":"plan 7 created","changePlan":{"id":7,"url":"/changeplans/7"}}}\n',
        '\n',
      ]),
      (type, data) => {
        events.push({ type, data })
      }
    )

    expect(events).toHaveLength(1)
    expect(
      parseToolChangePlanMeta(
        (
          events[0].data.tool_result as {
            changePlan?: unknown
          }
        ).changePlan
      )
    ).toMatchObject({ id: 7, url: '/changeplans/7' })
  })

  it('returns the message of an error event', async () => {
    const streamError = await readAIChatSSEStream(
      sseResponse(['event: error\ndata: {"message":"model unavailable"}\n\n']),
      () => {}
    )

    expect(streamError).toBe('model unavailable')
  })

  it('ignores invalid payloads and data without an event type', async () => {
    const events: Array<{ type: string; data: Record<string, unknown> }> = []

    const streamError = await readAIChatSSEStream(
      sseResponse([
        'event: tool_result\ndata: not-json\n\n',
        'data: {"orphan":true}\n\n',
      ]),
      (type, data) => {
        events.push({ type, data })
      }
    )

    expect(streamError).toBeNull()
    expect(events).toHaveLength(0)
  })

  it('throws when the response has no body', async () => {
    await expect(
      readAIChatSSEStream({} as unknown as Response, () => {})
    ).rejects.toThrow('No response body')
  })
})
