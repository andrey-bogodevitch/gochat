import { useEffect, useRef, useState } from 'react'
import type { EventEnvelope } from './events'

export type ConnectionStatus = 'connecting' | 'open' | 'reconnecting'

export function useRealtime(options: {
  onEvent: (event: EventEnvelope) => void
  onOpen: () => void
}) {
  const [status, setStatus] = useState<ConnectionStatus>('connecting')
  const onEventRef = useRef(options.onEvent)
  const onOpenRef = useRef(options.onOpen)
  onEventRef.current = options.onEvent
  onOpenRef.current = options.onOpen
  const socketRef = useRef<WebSocket | null>(null)

  useEffect(() => {
    let stopped = false
    let retry = 0
    let timer: number | undefined
    let socket: WebSocket | null = null

    const connect = () => {
      if (stopped) return
      setStatus(retry > 0 ? 'reconnecting' : 'connecting')
      const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
      socket = new WebSocket(`${protocol}//${window.location.host}/ws`)
      socketRef.current = socket
      socket.onopen = () => {
        if (stopped) return
        retry = 0
        setStatus('open')
        onOpenRef.current()
      }
      socket.onmessage = (event) => {
        try {
          const parsed = JSON.parse(event.data) as EventEnvelope
          if (parsed && typeof parsed.type === 'string') onEventRef.current(parsed)
        } catch {
          // Ignore malformed frames from the network boundary.
        }
      }
      socket.onclose = () => {
        if (stopped) return
        socketRef.current = null
        setStatus('reconnecting')
        const delay = Math.min(10000, 500 * 2 ** retry)
        retry += 1
        timer = window.setTimeout(connect, delay)
      }
      socket.onerror = () => {
        socket?.close()
      }
    }

    connect()
    return () => {
      stopped = true
      if (timer !== undefined) window.clearTimeout(timer)
      if (socket) {
        socket.onclose = null
        socket.close()
      }
      socketRef.current = null
    }
  }, [])

  function sendTyping(conversationId: number) {
    const socket = socketRef.current
    if (socket && socket.readyState === WebSocket.OPEN) {
      socket.send(JSON.stringify({ type: 'typing', conversation_id: conversationId }))
    }
  }

  return { status, sendTyping }
}
