import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import {
  fetchMarketplacePreview,
  jobEnded,
  useMarketplaceJob,
  useMarketplacePreview,
  type MarketplaceEntry,
  type MarketplacePreview,
} from '../../queries/pluginMarketplace'
import { InstallJobProgress } from './InstallJobProgress'
import type { UpdateOutcome } from './PluginUpdatesCard'

function Detail({ label, children }: { label: string; children: string }) {
  return (
    <div className="space-y-0.5">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="text-sm break-all">{children}</p>
    </div>
  )
}

// Set when the plugin is one of several being reviewed for "Update all".
export interface UpdateQueue {
  position: number
  total: number
  onDone: (outcome: UpdateOutcome) => void
}

interface SheetProps {
  entry: MarketplaceEntry
  onClose: () => void
  queue?: UpdateQueue
}

export function MarketplaceInstallDialog({
  entry,
  onClose,
  queue,
}: Readonly<Omit<SheetProps, 'entry'> & { entry: MarketplaceEntry | null }>) {
  if (!entry) return null
  return (
    <ConfirmSheet
      key={`${entry.source_id}/${entry.id}`}
      entry={entry}
      onClose={onClose}
      queue={queue}
    />
  )
}

// What the person saw; a difference means they have to look again.
function reviewed(pv: MarketplacePreview): string {
  return JSON.stringify([
    pv.entry.version,
    pv.entry.digest,
    pv.entry.abilities,
    pv.entry.outbound_hosts,
    pv.added_hosts,
    pv.effective_hosts,
  ])
}

function ConfirmSheet({ entry, onClose, queue }: Readonly<SheetProps>) {
  const { t } = useTranslation(['plugins', 'pluginUpdates'])
  const preview = useMarketplacePreview()
  const { start, job } = useMarketplaceJob()
  const [trust, setTrust] = useState(false)
  const [changed, setChanged] = useState(false)
  const [checking, setChecking] = useState(false)
  const [checkError, setCheckError] = useState('')
  const reported = useRef(false)
  const { mutate: loadPreview } = preview
  const request = { source_id: entry.source_id, id: entry.id }

  useEffect(() => {
    loadPreview({ source_id: entry.source_id, id: entry.id })
  }, [loadPreview, entry.source_id, entry.id])

  const pv = preview.data
  // Everything the plugin could reach, which is also what the server compares.
  const hosts = pv?.effective_hosts ?? pv?.entry.outbound_hosts ?? []
  const needsTrust = pv ? !pv.key_trusted : false
  const upgrade = pv?.action === 'upgrade'
  const state = job.data?.state
  const running = start.data !== undefined && !jobEnded(job.data) && !job.error
  const failed =
    preview.isError ||
    start.isError ||
    job.isError ||
    state === 'failed' ||
    state === 'rolled_back'

  useEffect(() => {
    if (state !== 'ready' || reported.current) return
    reported.current = true
    toast.add({
      type: 'success',
      title: t(upgrade ? 'marketplace.updated' : 'marketplace.installed', {
        name: entry.name,
      }),
    })
    if (queue) queue.onDone('updated')
    else onClose()
  }, [state, upgrade, entry.name, queue, onClose, t])

  const confirm = async () => {
    if (!pv) return
    setChecking(true)
    setCheckError('')
    try {
      const fresh = await fetchMarketplacePreview(request)
      if (reviewed(fresh) !== reviewed(pv)) {
        setChanged(true)
        setTrust(false)
        loadPreview(request)
        return
      }
      start.mutate({
        ...request,
        version: pv.entry.version,
        digest: pv.entry.digest,
        abilities: pv.entry.abilities,
        trust_key_id: needsTrust ? pv.key_id : undefined,
        outbound_hosts: pv.effective_hosts,
      })
    } catch (e) {
      setCheckError(e instanceof Error ? e.message : String(e))
    } finally {
      setChecking(false)
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t(
              upgrade
                ? 'marketplace.sheet.updateTitle'
                : 'marketplace.sheet.title',
              {
                name: entry.name,
              },
            )}
          </DialogTitle>
          <DialogDescription>
            {queue
              ? t('pluginUpdates:dialog.position', {
                  current: queue.position,
                  total: queue.total,
                })
              : t('marketplace.sheet.description')}
          </DialogDescription>
        </ModalHeader>
        {changed ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('pluginUpdates:dialog.changed')}
            </AlertDescription>
          </Alert>
        ) : null}
        {start.data ? (
          <InstallJobProgress
            job={job.data}
            readError={job.error?.message ?? ''}
            fromVersion={upgrade ? (pv?.installed_version ?? '') : ''}
          />
        ) : preview.isError ? (
          <Alert variant="destructive">
            <AlertTitle>{t('marketplace.sheet.failed')}</AlertTitle>
            <AlertDescription>
              {preview.error.message}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-2"
                onClick={() => loadPreview(request)}
              >
                {t('marketplace.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : !pv ? (
          <div className="space-y-2" aria-busy="true">
            <Skeleton className="h-4 w-2/3" />
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="h-16 w-full" />
          </div>
        ) : (
          <div className="space-y-4">
            <div>
              <p className="font-medium">
                {pv.entry.name} {pv.entry.version}
              </p>
              <p className="text-sm text-muted-foreground">
                {t('publisher', { publisher: pv.entry.publisher })}
              </p>
              {upgrade ? (
                <p className="mt-1 text-xs text-muted-foreground">
                  {t('review.upgradeFrom', { version: pv.installed_version })}
                </p>
              ) : null}
            </div>
            <Detail label={t('marketplace.sheet.source')}>
              {pv.source_name}
            </Detail>
            <Detail label={t('marketplace.sheet.key')}>
              {`${pv.key_name} (${pv.key_id})`}
            </Detail>
            <Detail label={t('marketplace.sheet.digest')}>
              {pv.entry.digest}
            </Detail>
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">
                {t('marketplace.sheet.abilities')}
              </legend>
              <ul className="space-y-1">
                {pv.entry.abilities.map((a) => (
                  <li
                    key={a}
                    className="flex flex-wrap items-start gap-2 text-sm"
                  >
                    <code className="rounded bg-muted px-1 py-0.5 text-xs">
                      {a}
                    </code>
                    <span className="text-muted-foreground">
                      {t(
                        a === 'read:sensitive'
                          ? 'abilities.readSensitive'
                          : 'abilities.read',
                      )}
                    </span>
                    {pv.added_abilities.includes(a) && upgrade ? (
                      <StatusBadge
                        tone="warning"
                        icon={TriangleAlertGlassIcon}
                        label={t('review.newAbility')}
                      />
                    ) : null}
                  </li>
                ))}
              </ul>
            </fieldset>
            <Detail label={t('approve.network')}>
              {hosts.length === 0
                ? t('approve.networkNone')
                : t('approve.networkHosts', {
                    hosts: hosts.join(', '),
                  })}
            </Detail>
            {upgrade && pv.added_hosts.length > 0 ? (
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span>{t('pluginUpdates:card.newHosts')}</span>
                {pv.added_hosts.map((h) => (
                  <code
                    key={h}
                    className="rounded bg-muted px-1 py-0.5 text-xs break-all"
                  >
                    {h}
                  </code>
                ))}
                <StatusBadge
                  tone="warning"
                  icon={TriangleAlertGlassIcon}
                  label={t('review.newAbility')}
                />
              </div>
            ) : null}
            {[...(pv.removed_abilities ?? []), ...(pv.removed_hosts ?? [])]
              .length > 0 ? (
              <p className="text-sm break-words text-muted-foreground">
                {t('pluginUpdates:dialog.removedAccess', {
                  items: [
                    ...(pv.removed_abilities ?? []),
                    ...(pv.removed_hosts ?? []),
                  ].join(', '),
                })}
              </p>
            ) : null}
            {hosts.length > 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('approve.networkNotePreview')}
              </p>
            ) : null}
            <p className="text-sm text-muted-foreground">
              {t('marketplace.sheet.exactly')}
            </p>
            {needsTrust ? (
              <div className="flex items-start gap-2">
                <Checkbox
                  id="marketplace-trust"
                  checked={trust}
                  onCheckedChange={setTrust}
                />
                <Label htmlFor="marketplace-trust" className="block">
                  {t('marketplace.sheet.trust', { name: pv.key_name })}
                  <span className="block text-sm font-normal text-muted-foreground">
                    {t('marketplace.sheet.trustHint')}
                  </span>
                </Label>
              </div>
            ) : null}
            {checkError || start.error ? (
              <p role="alert" className="text-sm text-destructive">
                {checkError || start.error?.message}{' '}
                {t('pluginUpdates:dialog.retryHint')}
              </p>
            ) : null}
          </div>
        )}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {start.data
              ? t('pluginUpdates:dialog.close')
              : t('marketplace.cancel')}
          </Button>
          {queue && !running && state !== 'ready' ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => queue.onDone(failed ? 'failed' : 'skipped')}
            >
              {failed
                ? t('pluginUpdates:dialog.next')
                : t('pluginUpdates:dialog.skip')}
            </Button>
          ) : null}
          {start.data ? null : (
            <Button
              type="button"
              disabled={
                !pv || (needsTrust && !trust) || checking || start.isPending
              }
              onClick={() => void confirm()}
            >
              {checking || start.isPending
                ? t('marketplace.sheet.pending')
                : t(
                    upgrade
                      ? (pv?.added_abilities.length ?? 0) +
                          (pv?.added_hosts.length ?? 0) >
                        0
                        ? 'pluginUpdates:dialog.approveUpdate'
                        : 'marketplace.sheet.update'
                      : 'marketplace.sheet.install',
                  )}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
