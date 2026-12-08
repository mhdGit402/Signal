import { useEffect, useRef, useState } from 'react'
import { signalSocketUrl } from '@/lib/api'
import type { WsEnvelope } from '@/lib/types'

export type SocketStatus = 'connecting' | 'open' | 'closed'

export function useSignalSocket(
  onMessage: (message: WsEnvelope) => void,
  exchange?: string,
  symbol?: string,
  timeframe?: string,
): SocketStatus {
  const handler = useRef(onMessage)
  handler.current = onMessage
  const [status, setStatus] = useState<SocketStatus>('connecting')

  useEffect(() => {
    let socket: WebSocket | null = null
    let disposed = false
    let retry: number | undefined

    const connect = () => {
      if (disposed) return
      setStatus('connecting')
      socket = new WebSocket(signalSocketUrl({ exchange, symbol, timeframe }))
      socket.onopen = () => setStatus('open')
      socket.onmessage = (event) => {
        try {
          const parsed = JSON.parse(event.data as string) as WsEnvelope
          handler.current(parsed)
        } catch {
          // Ignore malformed frames.
        }
      }
      socket.onclose = () => {
        setStatus('closed')
        if (!disposed) {
          retry = window.setTimeout(connect, 3000)
        }
      }
      socket.onerror = () => {
        socket?.close()
      }
    }

    connect()
    return () => {
      disposed = true
      if (retry) window.clearTimeout(retry)
      socket?.close()
    }
  }, [exchange, symbol, timeframe])

  return status
}

export function useTick(intervalMs: number): number {
  const [tick, setTick] = useState(0)
  useEffect(() => {
    const id = window.setInterval(() => setTick((value) => value + 1), intervalMs)
    return () => window.clearInterval(id)
  }, [intervalMs])
  return tick
}
