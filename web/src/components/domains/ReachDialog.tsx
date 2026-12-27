import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { toast } from '@/components/ui/toast'
import type { Domain } from '../../queries/domains'
import {
  useReachCheck,
  useSetDomainReach,
  type ReachCheck,
  type ReachChoice,
} from '../../queries/domainReach'
import { ForwardingValues } from './ForwardingValues'

const CHOICES: readonly ReachChoice[] = [
  'auto',
  'direct',
  'tunnel',
  'tailnet',
  'dns01',
]

function PortTiles({ check }: { check: ReachCheck }) {
  const { t } = useTranslation('domainReach')
  return (
    <ul className="grid grid-cols-2 gap-2">
      {check.ports.map((p) => {
        const ok = p.result === 'reachable'
        const Icon = ok ? CheckGlassIcon : CircleAlertGlassIcon
        return (
          <li
            key={p.port}
            className={cn(
              'flex items-center gap-2 rounded-md bg-muted/40 px-3 py-2 text-sm',
              ok && 'text-tone-success',
              p.result === 'unreachable' && 'text-tone-danger',
            )}
          >
            <Icon className="size-5 shrink-0" aria-hidden="true" />
            {t(`check.${p.result}`, { port: p.port })}
          </li>
        )
      })}
    </ul>
  )
}

/** ReachDialog shows how visitors reach one domain and offers the next step. */
export function ReachDialog({
  domain,
  onClose,
}: {
  domain: Domain
  onClose: () => void
}) {
  const { t } = useTranslation('domainReach')
  const current: ReachChoice =
    domain.reach_source === 'override' &&
    CHOICES.includes(domain.reach_mode as ReachChoice)
      ? (domain.reach_mode as ReachChoice)
      : 'auto'
  const [choice, setChoice] = useState<ReachChoice>(current)
  const save = useSetDomainReach(domain.domain)
  const check = useReachCheck()
  const mode = domain.reach_mode ?? 'undetermined'
  const blocked = mode === 'not_applicable'
  const changed = choice !== current
  // Leaving a private mode contacts a public certificate authority.
  const leavingPrivate =
    (mode === 'tunnel' || mode === 'tailnet') && choice !== mode
  const shown = choice === 'auto' ? mode : choice
  const result = check.data
  const closed = result?.ports.some((p) => p.result === 'unreachable') ?? false

  const error = save.error ?? check.error
  let line = t(`reason.${domain.reach_reason ?? 'no_evidence'}`)
  if (changed) line = leavingPrivate ? t('leaveTunnel') : t(`help.${choice}`)
  else if (result && !result.configured) line = t('check.notConfigured')
  else if (result?.error) line = t('check.failed', { error: result.error })
  else if (closed) line = t('check.recommendTunnel')
  if (error) line = error.message

  let primary = null
  if (changed) {
    primary = (
      <Button
        type="button"
        disabled={save.isPending}
        onClick={() => {
          save.mutate(
            { mode: choice, confirm: leavingPrivate },
            {
              onSuccess: () => {
                toast.add({ title: t('saved'), type: 'success' })
                onClose()
              },
            },
          )
        }}
      >
        {t('save')}
      </Button>
    )
  } else if (shown === 'tunnel') {
    primary = (
      <Button
        render={<Link to="/settings/cloudflare-tunnel" />}
        nativeButton={false}
      >
        {t('tunnelSettings')}
      </Button>
    )
  } else if (shown === 'tailnet') {
    primary = (
      <Button render={<Link to="/settings/tailscale" />} nativeButton={false}>
        {t('tailscaleSettings')}
      </Button>
    )
  } else if (closed) {
    primary = (
      <Button
        type="button"
        onClick={() => {
          setChoice('tunnel')
        }}
      >
        {t('check.useTunnel')}
      </Button>
    )
  } else if (!blocked) {
    primary = (
      <Button
        type="button"
        disabled={check.isPending}
        onClick={() => {
          check.mutate()
        }}
      >
        {check.isPending ? t('check.running') : t('check.run')}
      </Button>
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('title')}
      subtitle={domain.domain}
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <Badge
            variant={mode === 'undetermined' ? 'warning' : 'info'}
            className="text-sm"
          >
            {t(`mode.${mode}`)}
          </Badge>
          {domain.reach_source === 'override' ? (
            <Badge variant="muted" className="text-sm">
              {t('source.override')}
            </Badge>
          ) : null}
        </div>
        {blocked ? null : (
          <SegmentedControl
            aria-label={t('override')}
            value={choice}
            onValueChange={setChoice}
            options={CHOICES.map((c) => ({
              value: c,
              label: c === 'auto' ? t('auto') : t(`mode.${c}`),
            }))}
          />
        )}
        <p
          aria-live="polite"
          className={cn(
            'text-sm text-muted-foreground',
            (error || closed || leavingPrivate) && 'text-tone-danger',
          )}
        >
          {line}
        </p>
        {result?.configured ? <PortTiles check={result} /> : null}
        {blocked || ['tunnel', 'tailnet', 'dns01'].includes(shown) ? null : (
          <ForwardingValues withCheck={false} />
        )}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('close')}
        </Button>
        {primary}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 15fbb60f14a3
