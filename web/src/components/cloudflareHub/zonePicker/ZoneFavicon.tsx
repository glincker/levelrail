import { useEffect, useRef, useState } from 'react'
import { cn } from '@/lib/utils'
import { faviconUrl, monogramLetter, monogramTint } from './zoneMonogram'

const FAVICON_RETRY_MS = Number(
  import.meta.env.VITE_CF_FAVICON_RETRY_MS || 4000,
)

type Phase = 'image' | 'monogram'

// A pending favicon is fetched server side, so one late retry is enough.
async function isPending(url: string): Promise<boolean> {
  try {
    const res = await fetch(url, { credentials: 'same-origin' })
    if (res.ok) return false
    const body = (await res.json()) as {
      code?: string
      error?: string | { code?: string }
    }
    // The server sends error as a plain string; tolerate the nested code form.
    const code =
      typeof body.error === 'string'
        ? body.error
        : (body.error?.code ?? body.code)
    return code === 'favicon_pending'
  } catch {
    return false
  }
}

export function ZoneFavicon({
  zoneId,
  name,
  favicon,
  className,
}: Readonly<{
  zoneId: string
  name: string
  favicon: boolean | undefined
  className?: string
}>) {
  const [phase, setPhase] = useState<Phase>(favicon ? 'image' : 'monogram')
  const [loaded, setLoaded] = useState(false)
  const [bust, setBust] = useState(0)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => () => clearTimeout(timer.current), [])

  const onError = () => {
    setPhase('monogram')
    setLoaded(false)
    if (bust > 0) return
    void isPending(faviconUrl(zoneId)).then((pending) => {
      if (!pending) return
      timer.current = setTimeout(() => {
        setBust(1)
        setPhase('image')
      }, FAVICON_RETRY_MS)
    })
  }

  return (
    <span
      aria-hidden="true"
      className={cn(
        'relative inline-flex size-4 shrink-0 items-center justify-center overflow-hidden rounded-sm text-xs leading-none font-semibold',
        monogramTint(name),
        className,
      )}
    >
      <span data-testid="zone-monogram" className={loaded ? 'invisible' : ''}>
        {monogramLetter(name)}
      </span>
      {phase === 'image' ? (
        <img
          src={faviconUrl(zoneId, bust)}
          alt=""
          width={16}
          height={16}
          loading="lazy"
          decoding="async"
          onLoad={() => setLoaded(true)}
          onError={onError}
          className={cn(
            'absolute inset-0 size-4 object-contain',
            loaded ? '' : 'opacity-0',
          )}
        />
      ) : null}
    </span>
  )
}

// ref: 8d24f6a1c07e

// ref: dd5881bc00b6
