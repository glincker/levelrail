import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { healthOf } from '../lib/infraCanvasLayout'
import { ANNOUNCE_MS, healthChange } from '../lib/canvasHealthDiff'
import type { ProjectTopologyNode } from '../types/projectTopology'

const NAMES_MAX = 3

// One polite message at most every ANNOUNCE_MS, so a flapping map never spams a screen reader.
export function useCanvasHealthAnnouncer(
  nodes: ProjectTopologyNode[],
  off: boolean,
): string {
  const { t } = useTranslation('infraCanvas')
  const [message, setMessage] = useState('')
  const prev = useRef<Map<string, string> | null>(null)
  const pending = useRef<{ failed: string[]; recovered: string[] }>({
    failed: [],
    recovered: [],
  })
  const lastAt = useRef(0)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    const next = new Map(nodes.map((n) => [n.id, healthOf(n)]))
    const before = prev.current
    prev.current = next
    if (!before || off) return
    const labels = new Map(nodes.map((n) => [n.id, n.label]))
    const change = healthChange(before, next, labels)
    pending.current.failed.push(...change.failed)
    pending.current.recovered.push(...change.recovered)
    if (!pending.current.failed.length && !pending.current.recovered.length)
      return
    const flush = () => {
      timer.current = null
      const { failed, recovered } = pending.current
      pending.current = { failed: [], recovered: [] }
      const list = (names: string[]) =>
        names.length > NAMES_MAX
          ? t('announce.more', {
              names: names.slice(0, NAMES_MAX).join(', '),
              count: names.length - NAMES_MAX,
            })
          : names.join(', ')
      const parts: string[] = []
      if (failed.length)
        parts.push(t('announce.failed', { names: list(failed) }))
      if (recovered.length)
        parts.push(t('announce.recovered', { names: list(recovered) }))
      lastAt.current = Date.now()
      setMessage(parts.join('. '))
    }
    if (timer.current) return
    const wait = Math.max(0, lastAt.current + ANNOUNCE_MS - Date.now())
    timer.current = setTimeout(flush, wait)
  }, [nodes, off, t])

  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current)
    },
    [],
  )
  return message
}

// ref: c0be825f5608
