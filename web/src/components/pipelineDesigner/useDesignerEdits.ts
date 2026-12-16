import { useEffect, useRef, useState } from 'react'
import { useEditPipeline } from '../../queries/pipelines'
import type { PipelineEditOp } from '../../types/pipelines'

// Runs one edit at a time against the live YAML, which stays the source of truth.
export function useDesignerEdits(
  source: string,
  onChange?: (next: string) => void,
) {
  const { mutate, isPending, error, reset } = useEditPipeline()
  const live = useRef(source)
  useEffect(() => {
    live.current = source
  }, [source])
  const [history, setHistory] = useState({ baseline: '', count: 0, result: '' })

  const apply = (op: PipelineEditOp, done?: () => void) => {
    if (!onChange || isPending) {
      return
    }
    mutate(
      { yaml: source, op },
      {
        onSuccess: (res) => {
          // Typing while the request ran wins over its result.
          if (live.current !== source) {
            return
          }
          setHistory((h) => ({
            baseline: h.count > 0 ? h.baseline : source,
            count: h.count + 1,
            result: res.yaml,
          }))
          onChange(res.yaml)
          done?.()
        },
      },
    )
  }

  return {
    apply,
    pending: isPending,
    error,
    clearError: reset,
    changes: source === history.baseline ? 0 : history.count,
    result: history.result,
  }
}

// ref: c7e0b3e03858
