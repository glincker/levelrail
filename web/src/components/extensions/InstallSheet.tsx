import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  PlugGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useAbilities } from '@/hooks/useAbilities'
import {
  INSTALL_STEPS,
  type ProviderCatalogEntry,
} from '@/lib/nodeProviders/catalog'
import { cn } from '@/lib/utils'
import { ProviderModalHeader } from '@/components/nodeProviders/ProviderModalHeader'
import { useInstallJob, useStartInstallJob } from '@/queries/providerCatalog'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatCount } from '@/lib/format'

const MB = 1_000_000
// Lets the finished step list register before the sheet hands back to the wizard.
const READY_HOLD_MS = 900

function formatSize(bytes: number, locale: string): string {
  if (bytes <= 0) return ''
  return formatCount(
    bytes / MB,
    {
      style: 'unit',
      unit: 'megabyte',
      maximumFractionDigits: bytes < 10 * MB ? 1 : 0,
    },
    locale,
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <TruncatedText
        as="dd"
        text={value}
        className="truncate text-sm text-foreground"
      />
    </div>
  )
}

type StepState = 'done' | 'active' | 'pending' | 'failed'

function StepMark({ state }: { state: StepState }) {
  if (state === 'done')
    return (
      <CircleCheckGlassIcon
        aria-hidden="true"
        className="size-4 text-tone-success"
      />
    )
  if (state === 'failed')
    return (
      <TriangleAlertGlassIcon
        aria-hidden="true"
        className="size-4 text-tone-danger"
      />
    )
  return (
    <span
      aria-hidden="true"
      className={cn(
        'size-2.5 rounded-full',
        state === 'active'
          ? 'bg-state-accent motion-safe:animate-pulse'
          : 'bg-foreground/15',
      )}
    />
  )
}

// Install review and progress inside the Add server wizard; the server enforces the ability, this only gates the control.
export function InstallSheet({
  entry,
  onClose,
  onReady,
}: {
  entry: ProviderCatalogEntry
  onClose: () => void
  onReady: (id: string) => void
}) {
  const { t, i18n } = useTranslation('extensions')
  const { can } = useAbilities()
  const allowed = can('root')
  const start = useStartInstallJob()
  const [startedAt, setStartedAt] = useState(0)
  const jobId = start.data ?? null
  const jobQuery = useInstallJob(jobId, startedAt)
  const job = jobQuery.data
  const [reached, setReached] = useState(0)
  const announced = useRef(false)

  const status = job?.status ?? null
  const idx = status && status !== 'failed' ? INSTALL_STEPS.indexOf(status) : -1
  // Advances during render so a later failure still knows which step it stopped on.
  if (idx > reached) setReached(idx)
  useEffect(() => {
    if (status === 'ready' && !announced.current) {
      announced.current = true
      onReady(entry.id)
      const timer = window.setTimeout(onClose, READY_HOLD_MS)
      return () => window.clearTimeout(timer)
    }
    return undefined
  }, [status, entry.id, onReady, onClose])

  const failedMessage =
    status === 'failed'
      ? job?.error || t('failed.generic')
      : start.isError
        ? start.error.message
        : jobQuery.isError
          ? jobQuery.error.message
          : ''
  const failed = failedMessage !== ''
  const running = jobId !== null && !failed && status !== 'ready'
  const busy = start.isPending || running
  const begin = () => {
    announced.current = false
    setReached(0)
    setStartedAt(Date.now())
    start.reset()
    start.mutate(entry.id)
  }
  const sizeText = formatSize(entry.sizeBytes, i18n.language)
  const showProgress = busy || failed || status === 'ready'
  const tier = entry.trustTier
  const stepState = (i: number): StepState => {
    if (status === 'ready') return 'done'
    if (failed && i === reached) return 'failed'
    if (i < reached) return 'done'
    return i === reached && !failed && jobId ? 'active' : 'pending'
  }

  return (
    <Sheet open onOpenChange={(next) => !next && onClose()}>
      <SheetContent sizeKey="provider-install">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <PlugGlassIcon aria-hidden="true" className="size-5" />
            {t('sheet.title', { name: entry.name })}
          </SheetTitle>
          <SheetDescription className="flex flex-wrap items-center gap-2">
            {t('sheet.subtitle', { name: entry.name })}
            {tier ? (
              <Badge variant={tier === 'verified' ? 'success' : 'outline'}>
                {t(`trust.${tier}`, { defaultValue: tier })}
              </Badge>
            ) : null}
          </SheetDescription>
        </SheetHeader>
        <SheetBody className="space-y-4 px-4 pb-4">
          <ProviderModalHeader providerId={entry.id} entry={entry} />
          <dl className="grid grid-cols-3 gap-3 rounded-(--glinr-radius-card) border border-foreground/10 bg-foreground/4 p-3">
            <Fact
              label={t('facts.publisher')}
              value={entry.publisher || t('facts.unknown')}
            />
            <Fact
              label={t('facts.size')}
              value={sizeText || t('facts.unknown')}
            />
            <Fact
              label={t('facts.license')}
              value={entry.license || t('facts.unknown')}
            />
          </dl>
          <section aria-labelledby="install-egress" className="space-y-1.5">
            <h3 id="install-egress" className="text-sm font-medium">
              {t('egress.title')}
            </h3>
            {entry.egressHosts.length > 0 ? (
              <ul className="flex flex-wrap gap-1.5">
                {entry.egressHosts.map((h) => (
                  <li key={h}>
                    <code className="rounded-full bg-foreground/8 px-2 py-0.5 text-xs">
                      {h}
                    </code>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-sm text-muted-foreground">
                {t('egress.none')}
              </p>
            )}
          </section>
          {entry.credentialFields.length > 0 ? (
            <section aria-labelledby="install-fields" className="space-y-1.5">
              <h3 id="install-fields" className="text-sm font-medium">
                {t('credentials.title')}
              </h3>
              <ul className="flex flex-wrap gap-1.5">
                {entry.credentialFields.map((f) => (
                  <li key={f.name}>
                    <Badge variant="muted">
                      {f.label}
                      {f.secret ? ` (${t('credentials.secret')})` : ''}
                    </Badge>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          <p className="flex items-center gap-2 text-sm font-medium text-tone-warning">
            <TriangleAlertGlassIcon
              aria-hidden="true"
              className="size-4 shrink-0"
            />
            {t('warning')}
          </p>
          {showProgress ? (
            <section aria-labelledby="install-progress" className="space-y-1.5">
              <h3 id="install-progress" className="text-sm font-medium">
                {t('progress.title')}
              </h3>
              <ol className="space-y-1" aria-live="polite">
                {INSTALL_STEPS.map((step, i) => {
                  const state = stepState(i)
                  return (
                    <li
                      key={step}
                      data-state={state}
                      className="flex min-h-8 items-center gap-2 text-sm"
                    >
                      <span className="grid size-4 place-items-center">
                        <StepMark state={state} />
                      </span>
                      <span
                        className={cn(
                          state === 'pending' && 'text-muted-foreground',
                        )}
                      >
                        {t(`steps.${step}`)}
                      </span>
                      <span className="sr-only">{t(`state.${state}`)}</span>
                    </li>
                  )
                })}
              </ol>
            </section>
          ) : null}
          {failed ? (
            <p role="alert" className="text-sm text-tone-danger">
              {failedMessage}
            </p>
          ) : null}
        </SheetBody>
        <SheetFooter className="items-center gap-3">
          {!allowed ? (
            <p className="text-sm text-muted-foreground">{t('readOnly')}</p>
          ) : status === 'ready' ? (
            <Button type="button" onClick={onClose}>
              {t('done')}
            </Button>
          ) : (
            <Button type="button" onClick={begin} disabled={busy}>
              {failed ? t('retry') : t('install')}
            </Button>
          )}
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

// ref: 1d2dad8a2d14
