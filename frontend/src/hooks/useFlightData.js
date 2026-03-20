import { useState, useEffect, useRef, useCallback } from 'react'

const RECONNECT_DELAY_MS = 3000

export function useFlightData() {
  const [flights, setFlights]       = useState([])
  const [count, setCount]           = useState(0)
  const [lastUpdate, setLastUpdate] = useState(null)
  const [status, setStatus]         = useState('CONNECTING')
  const [countdown, setCountdown]   = useState(null)

  const wsRef           = useRef(null)
  const reconnectTimer  = useRef(null)
  const countdownTimer  = useRef(null)
  const isMounted       = useRef(true)

  const clearCountdown = useCallback(() => {
    if (countdownTimer.current) {
      clearInterval(countdownTimer.current)
      countdownTimer.current = null
    }
    setCountdown(null)
  }, [])

  const startCountdown = useCallback(() => {
    const totalSecs = Math.ceil(RECONNECT_DELAY_MS / 1000)
    setCountdown(totalSecs)
    let remaining = totalSecs - 1
    countdownTimer.current = setInterval(() => {
      if (remaining <= 0) {
        clearInterval(countdownTimer.current)
        countdownTimer.current = null
        setCountdown(null)
      } else {
        setCountdown(remaining--)
      }
    }, 1000)
  }, [])

  const connect = useCallback(() => {
    if (!isMounted.current) return

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const ws    = new WebSocket(`${proto}//${window.location.host}/ws`)
    wsRef.current = ws

    ws.onopen = () => {
      if (!isMounted.current) return
      setStatus('LIVE')
      clearCountdown()
      if (reconnectTimer.current) {
        clearTimeout(reconnectTimer.current)
        reconnectTimer.current = null
      }
    }

    ws.onmessage = (event) => {
      if (!isMounted.current) return
      try {
        const msg = JSON.parse(event.data)
        if (msg.type === 'flights') {
          setFlights(msg.flights ?? [])
          setCount(msg.count   ?? 0)
          setLastUpdate(new Date(msg.at * 1000))
        }
      } catch (e) {
        console.error('[ws] parse error', e)
      }
    }

    ws.onerror = () => { setStatus('ERROR') }

    ws.onclose = () => {
      if (!isMounted.current) return
      setStatus('RECONNECTING')
      startCountdown()
      reconnectTimer.current = setTimeout(() => {
        setStatus('CONNECTING')
        connect()
      }, RECONNECT_DELAY_MS)
    }
  }, [clearCountdown, startCountdown])

  useEffect(() => {
    isMounted.current = true
    connect()
    return () => {
      isMounted.current = false
      clearCountdown()
      if (reconnectTimer.current) clearTimeout(reconnectTimer.current)
      if (wsRef.current) {
        wsRef.current.onclose = null // prevent reconnect loop on unmount
        wsRef.current.close()
      }
    }
  }, [connect, clearCountdown])

  return { flights, count, lastUpdate, status, countdown }
}
