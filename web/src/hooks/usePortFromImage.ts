import { useEffect, useRef, useState } from 'react'
import { useImageExposedPorts } from '../queries/preflight'

// Fills an empty port from the picked image. A typed port is never replaced.
export function usePortFromImage({
  image,
  port,
  setPort,
}: {
  image: string
  port: string
  setPort: (value: string) => void
}) {
  const [picked, setPicked] = useState('')
  const active = picked !== '' && picked === image.trim() ? picked : ''
  const ports = useImageExposedPorts(active).data
  const filled = useRef('')

  useEffect(() => {
    if (!ports || (port !== '' && port !== filled.current)) return
    const next = ports[0] === undefined ? '' : String(ports[0])
    filled.current = next
    if (next !== port) setPort(next)
    // Only a new lookup result fills, so a field the user clears stays clear.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ports, active])

  const known = active !== '' && ports && ports.length > 0 ? ports : null
  return {
    lookUp: (ref: string) => {
      setPicked(ref.trim())
    },
    onPortEdit: () => {
      filled.current = ''
    },
    exposed: known?.join(', ') ?? '',
    first: known?.[0],
    useFirst: () => {
      if (known?.[0] === undefined) return
      filled.current = String(known[0])
      setPort(filled.current)
    },
    matches: known !== null && known.includes(Number(port)),
    mismatch: known !== null && port !== '' && !known.includes(Number(port)),
  }
}

// ref: cb5ab3c7f817
