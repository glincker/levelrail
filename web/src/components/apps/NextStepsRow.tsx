import { useMemo, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BellGlassIcon,
  DatabaseGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { LazyAddDomainsDialog } from '../LazyAddDomainsDialog'
import { CreateAlertRuleDialog } from '../CreateAlertRuleDialog'
import { useAppUrl } from '../overview/useAppUrl'
import { useAbilities } from '../../hooks/useAbilities'
import { useAlertRules } from '../../queries/alerts'
import { volumeBackupScheduleQueryOptions } from '../../queries/volumeBackupSchedule'
import { domainsQueryOptions } from '../../queries/domains'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'

// Session scoped so a dismissal never outlives the sign in on a shared browser.
const DISMISS_KEY = 'lr.nextSteps.dismissed'

function readDismissed(): string[] {
  try {
    const raw: unknown = JSON.parse(sessionStorage.getItem(DISMISS_KEY) ?? '[]')
    return Array.isArray(raw)
      ? raw.filter((v): v is string => typeof v === 'string')
      : []
  } catch {
    return []
  }
}

function writeDismissed(names: string[]) {
  try {
    sessionStorage.setItem(DISMISS_KEY, JSON.stringify(names))
  } catch {
    // Storage can be blocked; the row returns next load.
  }
}

const chipClass =
  'inline-flex min-h-6 items-center gap-1.5 rounded-md border border-border px-2.5 py-1 text-sm text-foreground hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'

function Chip({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <>
      {icon}
      {children}
    </>
  )
}

// Day 2 setup after the first good deploy: each chip hides once its step is done.
export function NextStepsRow({
  app,
  attempts,
}: {
  app: AppDetail
  attempts: DeployAttempt[]
}) {
  const { t } = useTranslation('appSetup')
  const url = useAppUrl(app)
  const { can } = useAbilities()
  const writable = can('write')
  const rules = useAlertRules(app.name)
  const firstVolume = app.volumes?.[0]?.name
  const schedule = useQuery({
    ...volumeBackupScheduleQueryOptions(app.name, firstVolume ?? ''),
    enabled: firstVolume !== undefined,
  })
  const [dismissed, setDismissed] = useState(() =>
    readDismissed().includes(app.name),
  )
  const [domainOpen, setDomainOpen] = useState(false)
  const domainTriggerRef = useRef<HTMLButtonElement>(null)
  const [alertOpen, setAlertOpen] = useState(false)

  const deployed = attempts.some((a) => a.status === 'succeeded')
  const showUrl = url !== null
  const showDomain = writable && (app.domains?.length ?? 0) === 0
  const showAlert =
    writable && rules.isSuccess && (rules.data?.length ?? 0) === 0
  const showBackup =
    writable &&
    firstVolume !== undefined &&
    schedule.isFetched &&
    !schedule.data?.schedule
  if (
    dismissed ||
    !deployed ||
    !(showUrl || showDomain || showAlert || showBackup)
  )
    return null

  const dismiss = () => {
    writeDismissed([...new Set([...readDismissed(), app.name])])
    setDismissed(true)
  }

  return (
    <section
      aria-label={t('nextSteps.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border bg-card px-3 py-2"
    >
      <p className="text-sm font-medium">{t('nextSteps.title')}</p>
      <ul className="order-last grid w-full min-w-0 list-none grid-cols-2 gap-2 p-0 sm:order-none sm:flex sm:w-auto sm:flex-1 sm:flex-wrap">
        {showUrl ? (
          <li>
            <a
              href={url}
              target="_blank"
              rel="noreferrer noopener"
              className={chipClass}
            >
              <Chip
                icon={<ExternalLinkGlassIcon className="size-4" aria-hidden />}
              >
                {t('nextSteps.openUrl')}
              </Chip>
            </a>
          </li>
        ) : null}
        {showDomain ? (
          <li>
            <button
              ref={domainTriggerRef}
              type="button"
              className={chipClass}
              onClick={() => {
                setDomainOpen(true)
              }}
            >
              <Chip icon={<GlobeGlassIcon className="size-4" aria-hidden />}>
                {t('nextSteps.addDomain')}
              </Chip>
            </button>
          </li>
        ) : null}
        {showAlert ? (
          <li>
            <button
              type="button"
              className={chipClass}
              onClick={() => {
                setAlertOpen(true)
              }}
            >
              <Chip icon={<BellGlassIcon className="size-4" aria-hidden />}>
                {t('nextSteps.turnOnAlert')}
              </Chip>
            </button>
          </li>
        ) : null}
        {showBackup ? (
          <li>
            <Link
              to="/apps/$name/volumes"
              params={{ name: app.name }}
              className={chipClass}
            >
              <Chip icon={<DatabaseGlassIcon className="size-4" aria-hidden />}>
                {t('nextSteps.setBackup')}
              </Chip>
            </Link>
          </li>
        ) : null}
      </ul>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="ml-auto"
        aria-label={t('nextSteps.dismiss')}
        onClick={dismiss}
      >
        <XGlassIcon className="size-4" aria-hidden="true" />
      </Button>
      {domainOpen ? (
        <NextStepsDomainDialog
          appName={app.name}
          onOpenChange={(next) => {
            setDomainOpen(next)
            // The dialog has no Trigger, so hand focus back to the chip by hand.
            if (!next)
              requestAnimationFrame(() => domainTriggerRef.current?.focus())
          }}
        />
      ) : null}
      {alertOpen ? (
        <CreateAlertRuleDialog
          appName={app.name}
          volumes={app.volumes}
          prefill={{
            kind: 'crashloop',
            name: t('nextSteps.alertName', { name: app.name }),
          }}
          onClose={() => {
            setAlertOpen(false)
          }}
        />
      ) : null}
    </section>
  )
}

// Loads the domain list only once the dialog opens, so the dialog can flag
// hostnames another app already claims, like the Domains page does.
function NextStepsDomainDialog({
  appName,
  onOpenChange,
}: {
  appName: string
  onOpenChange: (open: boolean) => void
}) {
  const { data: domains } = useQuery(domainsQueryOptions())
  const claimedBy = useMemo(
    () =>
      new Map(
        (domains ?? []).map((d) => [
          d.domain,
          d.kind === 'standalone' ? (d.target ?? d.domain) : d.service_name,
        ]),
      ),
    [domains],
  )
  return (
    <LazyAddDomainsDialog
      open
      onOpenChange={onOpenChange}
      apps={[{ name: appName }]}
      claimedBy={claimedBy}
      initialApp={appName}
    />
  )
}

// ref: e9e0d356e863
