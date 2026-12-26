import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { ProbeTarget } from '../../queries/appExposure'
import { ProbeNote, ScopeChip, SecurityChip } from './ReachParts'
import { useCopyAddress } from './useCopyAddress'
import { resolveSecurity, type ReachAddress } from './reachModel'
import { ClipReveal } from '@/components/ui/ClipReveal'

const DOT_CLASS = {
  ok: 'bg-tone-success',
  down: 'bg-tone-warning',
  unknown: 'bg-muted-foreground/40',
} as const

interface ReachRowProps {
  addr: ReachAddress
  appName: string
  probe?: ProbeTarget
  testing: boolean
  running?: boolean
  onTest: () => void
  onAllow: () => void
}

/** One address with its scope and security chips, plus test, copy and open. */
export function ReachRow({
  addr,
  appName,
  probe,
  testing,
  running = true,
  onTest,
  onAllow,
}: ReachRowProps) {
  const { t } = useTranslation('appAccess')
  const { copied, copy } = useCopyAddress()
  const what = t(`id.${addr.kind}`)
  const dot = probe ? (probe.ok ? 'ok' : 'down') : 'unknown'
  const showChange = addr.kind === 'public'
  return (
    <li className="flex flex-col gap-1 py-2 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span
            role="img"
            aria-label={t(`dot.${dot}`)}
            className={cn('size-2 shrink-0 rounded-full', DOT_CLASS[dot])}
          />
          <span className="text-sm font-medium">{what}</span>
          {running ? <ScopeChip scope={addr.scope} /> : null}
          {addr.via ? (
            <Badge variant="muted">{t(`via.${addr.via}`)}</Badge>
          ) : null}
          <SecurityChip security={resolveSecurity(addr, probe, running)} />
        </div>
        {addr.display ? (
          <code className="block truncate font-mono text-sm">
            <ClipReveal text={addr.display} />
            {addr.display}
          </code>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {t(`note.${addr.note}`, { address: addr.value })}
          {showChange ? (
            <>
              {' '}
              <Link
                to="/apps/$name/network"
                params={{ name: appName }}
                className="text-primary underline underline-offset-2"
              >
                {t('actions.change')}
              </Link>
            </>
          ) : null}
        </p>
        {probe ? <ProbeNote probe={probe} /> : null}
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-1">
        {addr.allowNetwork ? (
          <Button size="sm" variant="outline" onClick={onAllow}>
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('actions.allowNetwork')}
          </Button>
        ) : null}
        {addr.href ? (
          <Button size="sm" variant="ghost" disabled={testing} onClick={onTest}>
            {testing ? t('actions.testing') : t('actions.test')}
          </Button>
        ) : null}
        {addr.value ? (
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={
              copied ? t('actions.copied') : t('actions.copy', { what })
            }
            onClick={() => copy(addr.value)}
          >
            {copied ? (
              <CheckGlassIcon className="size-5" aria-hidden="true" />
            ) : (
              <CopyGlassIcon className="size-5" aria-hidden="true" />
            )}
          </Button>
        ) : null}
        {addr.href ? (
          <a
            href={addr.href}
            target="_blank"
            rel="noreferrer noopener"
            aria-label={t('actions.open', { what })}
            className={buttonVariants({ size: 'icon-sm', variant: 'ghost' })}
          >
            <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
          </a>
        ) : null}
      </div>
    </li>
  )
}
