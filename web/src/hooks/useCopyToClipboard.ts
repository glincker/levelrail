import { useEffect, useRef, useState } from 'react'
import { copyText } from '@/lib/clipboard'

// Shared copy with a "Copied" state that resets itself after resetDelayMs.
export function useCopyToClipboard(resetDelayMs = 2000) {
  const [copied, setCopied] = useState(false)
  const timeoutRef = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => {
    return () => {
      clearTimeout(timeoutRef.current)
    }
  }, [])

  function copy(value: string) {
    if (!value) return
    void copyText(value, () => {
      setCopied(true)
      clearTimeout(timeoutRef.current)
      timeoutRef.current = setTimeout(() => {
        setCopied(false)
      }, resetDelayMs)
    })
  }

  return { copied, copy }
}
