import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import {
  lostHostsOf,
  SwapError,
  SWAP_FAILED_CODE,
  type OwnCertValidation,
  type SwapHostResult,
} from '../../queries/tlsLibrary'
import { Summary } from '@/components/ui/summary'

/** What a replace or rollback would change for the hosts served today. */
export function SwapPreview({ preview }: { preview: OwnCertValidation }) {
  const { t } = useTranslation('ownCerts')
  const lost = lostHostsOf(preview)
  const auto = preview.impact.moves_to_automatic ?? []
  const changes = preview.impact.chain_or_issuer_changes ?? []
  if (lost.length === 0 && changes.length === 0) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {t('swap.noChange')}
      </p>
    )
  }
  return (
    <div
      role="status"
      className="max-h-40 space-y-1.5 overflow-y-auto rounded-md border border-tone-warning-border bg-tone-warning-soft p-3 text-xs"
    >
      {lost.length > 0 ? (
        <p>
          <span className="font-semibold">{t('swap.lost')}</span>{' '}
          {lost.join(', ')}
        </p>
      ) : null}
      {auto.length > 0 ? (
        <p>
          <span className="font-semibold">{t('swap.automatic')}</span>{' '}
          {auto.join(', ')}
        </p>
      ) : null}
      {changes.length > 0 ? (
        <ul className="space-y-0.5">
          {changes.map((c) => (
            <li key={c.host}>
              <span className="font-mono">{c.host}</span>{' '}
              {c.chain_changed
                ? t('swap.chainChanged')
                : t('swap.issuerChanged', {
                    from: c.from_issuer,
                    to: c.to_issuer,
                  })}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

export function LostHostsConfirm({
  hosts,
  checked,
  onChange,
}: {
  hosts: readonly string[]
  checked: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation('ownCerts')
  if (hosts.length === 0) return null
  return (
    <Label className="flex items-start gap-2 text-sm font-normal">
      <Checkbox
        checked={checked}
        onCheckedChange={(v) => {
          onChange(v === true)
        }}
      />
      <span>{t('swap.confirmLost', { hosts: hosts.join(', ') })}</span>
    </Label>
  )
}

export function SkipCheckToggle({
  checked,
  onChange,
}: {
  checked: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation('ownCerts')
  return (
    <details className="text-xs">
      <Summary className="text-muted-foreground">{t('swap.advanced')}</Summary>
      <div className="mt-2 space-y-1">
        <Label className="flex items-center gap-2 text-xs font-normal">
          <Checkbox
            checked={checked}
            onCheckedChange={(v) => {
              onChange(v === true)
            }}
          />
          {t('swap.skip')}
        </Label>
        {checked ? (
          <p role="alert" className="text-tone-warning">
            {t('swap.skipWarning')}
          </p>
        ) : null}
      </div>
    </details>
  )
}

export function SwapHostList({ hosts }: { hosts: readonly SwapHostResult[] }) {
  const { t } = useTranslation('ownCerts')
  if (hosts.length === 0) return null
  return (
    <ul
      aria-label={t('swap.results')}
      className="max-h-40 divide-y divide-border overflow-y-auto rounded-md border border-border text-xs"
    >
      {hosts.map((h) => (
        <li key={h.host} className="flex items-center gap-2 px-3 py-1.5">
          {h.ok ? (
            <CircleCheckGlassIcon
              size="1.2em"
              aria-hidden="true"
              className="shrink-0 text-tone-success"
            />
          ) : (
            <CircleXGlassIcon
              size="1.2em"
              aria-hidden="true"
              className="shrink-0 text-tone-danger"
            />
          )}
          <span className="font-mono">{h.host}</span>
          <span className="min-w-0 flex-1 text-right break-words text-muted-foreground">
            {h.ok ? t('swap.hostOk') : h.detail || t('swap.hostFailed')}
          </span>
        </li>
      ))}
    </ul>
  )
}

/** A refused swap: the reason, what each host served and whether it was undone. */
export function SwapFailure({ error }: { error: Error | null }) {
  const { t } = useTranslation('ownCerts')
  if (!(error instanceof SwapError) || error.body?.code !== SWAP_FAILED_CODE) {
    return null
  }
  return (
    <div className="space-y-2">
      <Badge variant="destructive">
        {error.body.rolled_back
          ? t('swap.rolledBack', { version: error.body.active_version })
          : t('swap.notRolledBack')}
      </Badge>
      <SwapHostList hosts={error.body.swap_check ?? []} />
    </div>
  )
}

// ref: 919c7826a499
