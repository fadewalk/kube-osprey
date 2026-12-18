import {
  createContext,
  ReactNode,
  useCallback,
  useContext,
  useMemo,
  useState,
} from 'react'
import { useLocation, useParams } from 'react-router-dom'

import {
  PageContext,
  QueuedAIChatPrompt,
} from '@/components/ai-chat/ai-chat-types'
import { toSingularResource } from '@/components/ai-chat/ai-chat-utils'

interface AIChatContextType {
  isOpen: boolean
  openChat: () => void
  closeChat: () => void
  toggleChat: () => void
  openChatWithPrompt: (prompt: string, options?: { autoSend?: boolean }) => void
  queuedPrompt: QueuedAIChatPrompt | null
  consumeQueuedPrompt: () => void
  pageContext: PageContext
}

const AIChatContext = createContext<AIChatContextType | undefined>(undefined)

export function AIChatProvider({ children }: { children: ReactNode }) {
  const [isOpen, setIsOpen] = useState(false)
  const [queuedPrompt, setQueuedPrompt] = useState<QueuedAIChatPrompt | null>(
    null
  )
  const location = useLocation()
  const params = useParams()

  const openChat = useCallback(() => {
    setIsOpen(true)
  }, [])

  const closeChat = useCallback(() => {
    setIsOpen(false)
  }, [])

  const toggleChat = useCallback(() => {
    setIsOpen((prev) => !prev)
  }, [])

  // Opens the chat with a pre-filled prompt. The chat panel consumes the
  // queued prompt once it is mounted and idle; `id` is a nonce so repeated
  // prompts with identical text still trigger consumption.
  const openChatWithPrompt = useCallback(
    (prompt: string, options?: { autoSend?: boolean }) => {
      const text = prompt.trim()
      if (!text) return
      setIsOpen(true)
      setQueuedPrompt({
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 9)}`,
        text,
        autoSend: options?.autoSend ?? true,
      })
    },
    []
  )

  const consumeQueuedPrompt = useCallback(() => {
    setQueuedPrompt(null)
  }, [])

  const pageContext = useMemo<PageContext>(() => {
    const path = location.pathname
    const searchParams = new URLSearchParams(location.search)

    if (path === '/ai-chat-box') {
      return {
        page: searchParams.get('page') || 'overview',
        namespace: searchParams.get('namespace') || '',
        resourceName: searchParams.get('resourceName') || '',
        resourceKind: toSingularResource(
          searchParams.get('resourceKind') || ''
        ),
      }
    }

    const resource = params.resource || ''
    const name = params.name || ''
    const namespace = params.namespace || ''
    const normalizedKind = toSingularResource(resource)

    let page = 'overview'
    if (path === '/' || path === '/dashboard') {
      page = 'overview'
    } else if (name) {
      page = `${normalizedKind}-detail`
    } else if (resource) {
      page = `${resource}-list`
    }

    return {
      page,
      namespace,
      resourceName: name,
      resourceKind: normalizedKind,
    }
  }, [
    location.pathname,
    location.search,
    params.resource,
    params.name,
    params.namespace,
  ])

  return (
    <AIChatContext.Provider
      value={{
        isOpen,
        openChat,
        closeChat,
        toggleChat,
        openChatWithPrompt,
        queuedPrompt,
        consumeQueuedPrompt,
        pageContext,
      }}
    >
      {children}
    </AIChatContext.Provider>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export function useAIChatContext() {
  const context = useContext(AIChatContext)
  if (context === undefined) {
    throw new Error('useAIChatContext must be used within an AIChatProvider')
  }
  return context
}
