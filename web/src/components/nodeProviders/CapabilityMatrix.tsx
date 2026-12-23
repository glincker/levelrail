import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { cn } from '@/lib/utils'
import {
  KNOWN_CAPABILITY_IDS,
  capabilitySummary,
  createServersBlocked,
  type Capability,
  type CapabilityState,
} from './capabilityParse'

const DOT: Record<CapabilityState, string> = {
  enabled: 'bg-tone-success-solid',
  partial: 'bg-tone-warning-solid',
  off: 'bg-muted-foreground',
  unknown: 'border border-muted-foreground bg-transparent',
}

function CopyChip({ value }: { value: string }) {
  const { t } = useTranslation('extensions')
  const { copied, copy } = useCopyToClipboard()
  return (
    <button
      type="button"
      onClick={() => copy(value)}
      aria-label={t('capabilities.copy', { value })}
      className="inline-flex max-w-full items-center gap-1 rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs break-all text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
    >
      <span className="min-w-0 break-all">{value}</span>
      {copied ? (
        <CheckGlassIcon aria-hidden="true" className="size-3 shrink-0" />
      ) : (
        <CopyGlassIcon aria-hidden="true" className="size-3 shrink-0" />
      )}
    </button>
  )
}

function CapabilityRow({ cap }: { cap: Capability }) {
  const { t } = useTranslation('extensions')
  const known = (KNOWN_CAPABILITY_IDS as readonly string[]).includes(cap.id)
  const label = known
    ? t(`capabilities.label.${cap.id}`)
    : t('capabilities.genericLabel')
  const open = cap.state !== 'enabled'
  return (
    <li className="space-y-1 py-1.5">
      <div className="flex items-center gap-2 text-sm">
        <span
          aria-hidden="true"
          className={cn('size-2 shrink-0 rounded-full', DOT[cap.state])}
        />
        <span className="min-w-0 flex-1 break-words">{label}</span>
        <span className="shrink-0 text-xs text-muted-foreground">
          {t(`capabilities.state.${cap.state}`)}
        </span>
      </div>
      {open && cap.needs.length > 0 ? (
        <p className="flex flex-wrap items-center gap-1.5 pl-4 text-xs text-muted-foreground">
          <span>{t('capabilities.needs')}</span>
          {cap.needs.map((n) => (
            <CopyChip key={n} value={n} />
          ))}
        </p>
      ) : null}
      {open && cap.unlockedBy.length > 0 ? (
        <p className="flex flex-wrap items-center gap-1.5 pl-4 text-xs text-muted-foreground">
          <span>{t('capabilities.unlockedBy')}</span>
          {cap.unlockedBy.map((n) => (
            <span
              key={n}
              className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs break-all text-foreground"
            >
              {n}
            </span>
          ))}
        </p>
      ) : null}
    </li>
  )
}

/** Compact permission matrix: summary, one row per capability, one recheck action when needed. */
export function CapabilityMatrix({
  capabilities,
  onRecheck,
  rechecking = false,
  className,
}: {
  capabilities: Capability[]
  onRecheck?: () => void
  rechecking?: boolean
  className?: string
}) {
  const { t } = useTranslation('extensions')
  if (capabilities.length === 0) return null
  const { enabled, total, attention } = capabilitySummary(capabilities)
  return (
    <section
      aria-label={t('capabilities.title')}
      className={cn('space-y-1 rounded-lg border border-border p-3', className)}
    >
      <h3 className="text-sm font-medium">
        {t('capabilities.summary', { enabled, total })}
      </h3>
      {createServersBlocked(capabilities) ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('capabilities.cannotCreate')}
        </p>
      ) : null}
      <ul className="divide-y divide-border">
        {capabilities.map((c) => (
          <CapabilityRow key={c.id} cap={c} />
        ))}
      </ul>
      {attention && onRecheck ? (
        <div className="flex items-center gap-2 pt-1">
          <Button
            type="button"
            size="sm"
            onClick={onRecheck}
            disabled={rechecking}
          >
            {rechecking ? <LevelrailLoader size="inline" decorative /> : null}
            {t('capabilities.recheck')}
          </Button>
        </div>
      ) : null}
    </section>
  )
}

// ref: a4b8a708d84b
