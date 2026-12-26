import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  LoaderCircleGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import type { ProbeTarget } from '../../queries/appExposure'
import { ProbeNote, ScopeChip, SecurityChip } from './ReachParts'
import { TemporaryAddress } from './TemporaryAddress'
import { useCopyAddress } from './useCopyAddress'
import { resolveSecurity, type ReachAddress } from './reachModel'
import { useAppAsleep } from '../../queries/appSleep'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { ClipReveal } from '@/components/ui/ClipReveal'

type HeroStatus =
  'live' | 'down' | 'unchecked' | 'checking' | 'stopped' | 'asleep'

function StatusPill({ status }: { status: HeroStatus }) {
  const { t } = useTranslation('appAccess')
  const map = {
    live: { variant: 'success', Icon: CircleCheckGlassIcon },
    down: { variant: 'warning', Icon: TriangleAlertGlassIcon },
    unchecked: { variant: 'muted', Icon: CircleDashedGlassIcon },
    checking: { variant: 'muted', Icon: LoaderCircleGlassIcon },
    stopped: { variant: 'muted', Icon: CircleDashedGlassIcon },
    asleep: { variant: 'muted', Icon: CircleDashedGlassIcon },
  } as const
  const { variant, Icon } = map[status]
  return (
    <Badge variant={variant} role="status">
      <SpinIcon
        icon={Icon}
        size="1.4em"
        aria-hidden="true"
        className={status === 'checking' ? 'lr-spin' : ''}
      />
      {t(`status.${status}`)}
    </Badge>
  )
}

interface ReachHeroProps {
  addr: ReachAddress
  appName: string
  running: boolean
  probe?: ProbeTarget
  checking: boolean
  onRecheck: () => void
  onAllow: () => void
  /** The one next step, shown beside open and copy. */
  next?: ReactNode
}

/** The best address to open, with its live status and TLS state. */
export function ReachHero({
  addr,
  appName,
  running,
  probe,
  checking,
  onRecheck,
  onAllow,
  next,
}: ReachHeroProps) {
  const { t } = useTranslation('appAccess')
  const { copied, copy } = useCopyAddress()
  const asleep = useAppAsleep(appName)
  const status: HeroStatus = asleep
    ? 'asleep'
    : !running
      ? 'stopped'
      : checking
        ? 'checking'
        : probe
          ? probe.ok
            ? 'live'
            : 'down'
          : 'unchecked'
  return (
    <section
      aria-label={t('hero.title')}
      className="space-y-2 rounded-lg border border-tone-info-border bg-tone-info-soft px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        <StatusPill status={status} />
        <code className="min-w-0 flex-[1_1_14rem] truncate font-mono text-sm font-medium">
          <ClipReveal text={addr.display} />
          {addr.display}
        </code>
        {addr.via ? (
          <Badge variant="muted">{t(`via.${addr.via}`)}</Badge>
        ) : null}
        <SecurityChip security={resolveSecurity(addr, probe, running)} />
        {running ? <ScopeChip scope={addr.scope} /> : null}
        <div className="flex shrink-0 items-center gap-1">
          <a
            href={addr.href}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ size: 'sm', variant: 'default' })}
          >
            <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
            {t('actions.openApp')}
          </a>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={copied ? t('actions.copied') : t('actions.copyUrl')}
            onClick={() => copy(addr.value)}
          >
            {copied ? (
              <CheckGlassIcon className="size-5" aria-hidden="true" />
            ) : (
              <CopyGlassIcon className="size-5" aria-hidden="true" />
            )}
          </Button>
          {next}
          {running ? (
            <Button
              size="sm"
              variant="ghost"
              disabled={checking}
              onClick={onRecheck}
            >
              {t('actions.recheck')}
            </Button>
          ) : null}
        </div>
      </div>
      <TemporaryAddress
        appName={appName}
        temporary={addr.automatic || addr.via === 'auto_dns'}
        ownDomain={addr.kind === 'domain' && !addr.automatic}
      />
      {probe && !checking ? <ProbeNote probe={probe} /> : null}
      {status === 'down' ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-background/60 px-2 py-1.5">
          <p className="text-xs">{t('hero.fixTitle')}</p>
          <Button size="sm" variant="outline" onClick={onAllow}>
            {t('actions.openOnNetwork')}
          </Button>
          <Link
            to="/apps/$name/network"
            params={{ name: appName }}
            className={buttonVariants({ size: 'sm', variant: 'outline' })}
          >
            {t('actions.addDomain')}
          </Link>
        </div>
      ) : null}
      {!running && !asleep ? (
        <p className="text-xs text-muted-foreground">{t('hero.stopped')}</p>
      ) : null}
    </section>
  )
}
