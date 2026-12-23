import { copyText } from '@/lib/clipboard'
import { useEffect, useRef, useState } from 'react'

const COPIED_MS = 2000

/** Copies a value; when the clipboard is refused it selects the text instead. */
export function useCopyText(value: string, onCopied?: () => void) {
  const [state, setState] = useState<'idle' | 'copied' | 'manual'>('idle')
  const valueRef = useRef<HTMLSpanElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => () => clearTimeout(timer.current), [])

  function reset() {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setState('idle'), COPIED_MS)
  }

  function selectValue() {
    const node = valueRef.current
    if (!node) return
    const range = document.createRange()
    range.selectNodeContents(node)
    const selection = window.getSelection()
    selection?.removeAllRanges()
    selection?.addRange(range)
  }

  async function copy() {
    if (await copyText(value)) {
      setState('copied')
      onCopied?.()
    } else {
      selectValue()
      setState('manual')
    }
    reset()
  }

  return { state, valueRef, copy }
}

// ref: 7a55edd106b1
