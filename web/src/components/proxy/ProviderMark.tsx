// The proxy's own mark. HAProxy has none in our icon set, so it gets a monogram.
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import type { ProxyProviderKind } from '../../queries/proxyIntegration'

const MARKS: Partial<Record<ProxyProviderKind, BrandIconName>> = {
  embedded: 'caddy',
  caddy: 'caddy',
  traefik: 'traefik',
  nginx: 'nginx',
}

export function ProviderMark({
  kind,
  className,
}: {
  kind: ProxyProviderKind
  className?: string
}) {
  const name = MARKS[kind]
  return (
    <span
      aria-hidden="true"
      className={cn(
        'grid size-11 shrink-0 place-items-center rounded-xl bg-muted',
        className,
      )}
    >
      {name ? (
        <BrandIcon name={name} className="size-6" />
      ) : (
        <span className="font-mono text-sm font-bold tracking-tighter text-sky-700 dark:text-sky-300">
          HA
        </span>
      )}
    </span>
  )
}

// ref: 6805f6d4faf4
