import {
  createContext,
  use,
  useCallback,
  useRef,
  useState,
  type FormEvent,
} from 'react'
import { useUnsavedGuard } from './useUnsavedGuard'

const ReleaseContext = createContext<() => void>(() => {})

/** Call right before leaving for the app that was just created. */
export const useReleaseNewAppGuard = () => use(ReleaseContext)

export const NewAppReleaseProvider = ReleaseContext.Provider

/** Asks before leaving once something was typed into the wrapped form. */
export function useNewAppGuard() {
  const [dirty, setDirty] = useState(false)
  const released = useRef(false)
  const release = useCallback(() => {
    released.current = true
  }, [])
  // The wizard keeps its step in the search params: same page, nothing lost.
  const node = useUnsavedGuard(
    dirty,
    ({ current, next }) =>
      !released.current && current.pathname !== next.pathname,
  )
  const markDirty = useCallback((event: FormEvent) => {
    const field = event.target
    const typed =
      (field instanceof HTMLInputElement && field.type !== 'search') ||
      field instanceof HTMLTextAreaElement
    if (typed && field.value !== '') setDirty(true)
  }, [])
  return { node, markDirty, release }
}

// ref: 4a088fc42a7f
