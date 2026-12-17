import { useEffect, useRef, useState, type ReactNode } from 'react'

/**
 * Mounts its children only once the enclosing SettingsSection body is open,
 * so collapsed groups issue no requests. Stays mounted after the first open.
 */
export function OpenedBody({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [opened, setOpened] = useState(false)

  useEffect(() => {
    if (opened) return
    // The section toggles the hidden attribute on its body, the parent here.
    const body = ref.current?.parentElement
    if (!body) return
    const sync = () => {
      if (!body.hidden) setOpened(true)
    }
    sync()
    const observer = new MutationObserver(sync)
    observer.observe(body, { attributes: true, attributeFilter: ['hidden'] })
    return () => {
      observer.disconnect()
    }
  }, [opened])

  return (
    <div ref={ref} className="space-y-3 px-4 py-3">
      {opened ? children : null}
    </div>
  )
}

// ref: db3f648871dc
