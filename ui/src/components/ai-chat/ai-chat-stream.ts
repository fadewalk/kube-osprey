import { ToolChangePlanMeta } from './ai-chat-types'

type SSEEventHandler = (
  eventType: string,
  data: Record<string, unknown>
) => void

// Validates the optional changePlan object on a tool_result SSE payload.
// Returns undefined for absent/malformed data; only internal SPA paths
// (leading '/') are accepted so the card always navigates safely.
export function parseToolChangePlanMeta(
  raw: unknown
): ToolChangePlanMeta | undefined {
  if (raw == null || typeof raw !== 'object') return undefined
  const record = raw as Record<string, unknown>

  const id =
    typeof record.id === 'number'
      ? record.id
      : typeof record.id === 'string'
        ? Number(record.id)
        : NaN
  if (!Number.isFinite(id) || id <= 0) return undefined

  const url = typeof record.url === 'string' ? record.url.trim() : ''
  if (!url.startsWith('/')) return undefined

  const affectedGpuCount =
    typeof record.affectedGpuCount === 'number' &&
    Number.isFinite(record.affectedGpuCount)
      ? record.affectedGpuCount
      : undefined

  const namespaces = Array.isArray(record.namespaces)
    ? record.namespaces.filter(
        (ns): ns is string => typeof ns === 'string' && ns.trim() !== ''
      )
    : undefined

  return {
    id,
    description:
      typeof record.description === 'string' ? record.description : '',
    status: typeof record.status === 'string' ? record.status : '',
    dangerLevel:
      typeof record.dangerLevel === 'string' ? record.dangerLevel : '',
    riskLevel:
      typeof record.riskLevel === 'string' && record.riskLevel.trim() !== ''
        ? record.riskLevel
        : undefined,
    affectedGpuCount,
    namespaces: namespaces && namespaces.length > 0 ? namespaces : undefined,
    url,
  }
}

export async function readAIChatSSEStream(
  response: Response,
  onEvent: SSEEventHandler
): Promise<string | null> {
  const reader = response.body?.getReader()
  if (!reader) throw new Error('No response body')

  const decoder = new TextDecoder()
  let buffer = ''
  let eventType = ''
  let eventDataLines: string[] = []
  let streamError: string | null = null

  const flushEvent = () => {
    if (!eventType || eventDataLines.length === 0) {
      eventType = ''
      eventDataLines = []
      return
    }

    try {
      const data = JSON.parse(eventDataLines.join('\n'))
      if (
        eventType === 'error' &&
        streamError == null &&
        typeof data?.message === 'string' &&
        data.message.trim() !== ''
      ) {
        streamError = data.message
      }
      onEvent(eventType, data)
    } catch {
      // ignore invalid SSE payload
    }

    eventType = ''
    eventDataLines = []
  }

  const processLine = (line: string) => {
    if (line.startsWith('event: ')) {
      eventType = line.slice(7).trim()
    } else if (line.startsWith('data: ')) {
      eventDataLines.push(line.slice(6))
    } else if (line === '') {
      flushEvent()
    }
  }

  while (true) {
    const { done, value } = await reader.read()
    if (done) {
      break
    }

    buffer += decoder.decode(value, { stream: true })
    const lines = buffer.split('\n')
    buffer = lines.pop() || ''

    for (const line of lines) {
      processLine(line)
    }
  }

  buffer += decoder.decode()
  const remainingLines = buffer.split('\n')
  buffer = remainingLines.pop() || ''
  for (const line of remainingLines) {
    processLine(line)
  }

  if (buffer.trim() !== '') {
    processLine(buffer.trim())
  }
  flushEvent()

  return streamError
}
