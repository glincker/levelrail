// Dialogs behind a route's row actions. Each one shows what it will touch and
// reports only what this action's own request returned.
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { DomainDiagnoseDialog } from '@/components/domains/DomainDiagnoseDialog'
import { StandaloneDomainForm } from '@/components/domains/StandaloneDomainForm'
import { useDetachDomain } from '../../queries/domainAttach'
import { useRenewCertificate } from '../../queries/domainCert'
import { useRetryProxyCert } from '../../queries/proxyIntegration'
import {
  useDeleteStandaloneDomain,
  type StandaloneDomain,
} from '../../queries/standaloneDomains'
import type { RouteRow } from './proxyModel'
import { sameRoute, type RouteAction } from './routeActions'
import { routeCommands, type RouteCommand } from './routeCommands'

interface DialogProps {
  row: RouteRow
  onClose: () => void
}

function Shell({
  title,
  subtitle,
  onClose,
  children,
}: {
  title: string
  subtitle?: string
  onClose: () => void
  children: React.ReactNode
}) {
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={title}
      subtitle={subtitle}
    >
      {children}
    </ModalShell>
  )
}

function CommandLine({ item }: { item: RouteCommand }) {
  const { t } = useTranslation('proxyPage')
  return (
    <li className="space-y-1">
      <span className="text-xs font-medium">{t(`routes.menu.${item.id}`)}</span>
      <span className="flex items-center gap-2 rounded-lg bg-muted py-1 pr-1 pl-3">
        <code className="min-w-0 flex-1 font-mono text-xs break-all">
          {item.command}
        </code>
        <CopyButton value={item.command} />
      </span>
    </li>
  )
}

function CommandsDialog({
  row,
  target,
  fronted,
  onClose,
}: DialogProps & { target: string; fronted: boolean }) {
  const { t } = useTranslation('proxyPage')
  return (
    <Shell title={t('cli.title', { domain: row.domain })} onClose={onClose}>
      <ul className="space-y-3">
        {routeCommands(row, target, fronted).map((item) => (
          <CommandLine key={item.id} item={item} />
        ))}
      </ul>
    </Shell>
  )
}

function RenewDialog({ row, onClose }: DialogProps) {
  const { t } = useTranslation('proxyPage')
  const renew = useRenewCertificate(row.app, row.domain)
  return (
    <Shell
      title={t('renew.title', { domain: row.domain })}
      subtitle={t('renew.text')}
      onClose={onClose}
    >
      <div aria-live="polite">
        {renew.isSuccess ? (
          <p className="text-sm">{t('renew.started')}</p>
        ) : null}
      </div>
      {renew.error ? <ApiErrorAlert error={renew.error} /> : null}
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t(renew.isSuccess ? 'close' : 'cancel')}
        </Button>
        {renew.isSuccess ? null : (
          <Button disabled={renew.isPending} onClick={() => renew.mutate()}>
            {t('routes.menu.renew')}
          </Button>
        )}
      </ModalFooter>
    </Shell>
  )
}

function RetryDialog({ row, onClose }: DialogProps) {
  const { t } = useTranslation('proxyPage')
  const retry = useRetryProxyCert()
  const result = retry.data
  return (
    <Shell
      title={t('retryCert.title', { domain: row.domain })}
      subtitle={t('retryCert.text')}
      onClose={onClose}
    >
      <div aria-live="polite">
        {result ? (
          <p className="text-sm">
            {result.last_error || result.hint || t('retryCert.done')}
          </p>
        ) : null}
      </div>
      {retry.error ? <ApiErrorAlert error={retry.error} /> : null}
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t(result ? 'close' : 'cancel')}
        </Button>
        <Button
          disabled={retry.isPending}
          onClick={() => retry.mutate(row.domain)}
        >
          {t('routes.menu.retry')}
        </Button>
      </ModalFooter>
    </Shell>
  )
}

function RemoveDialog({
  row,
  current,
  fronted,
  onClose,
}: DialogProps & { current: RouteRow | undefined; fronted: boolean }) {
  const { t } = useTranslation('proxyPage')
  const client = useQueryClient()
  const drop = useDeleteStandaloneDomain()
  const detach = useDetachDomain()
  const plan = useDetachDomain()
  const app = row.type === 'app'
  const input = {
    app_id: row.app,
    hostname: row.domain,
    remove_dns: false,
    force: false,
  }
  const planRun = plan.mutate
  useEffect(() => {
    if (row.type !== 'app') return
    planRun({
      input: {
        app_id: row.app,
        hostname: row.domain,
        remove_dns: false,
        force: false,
      },
      dryRun: true,
    })
  }, [planRun, row])

  const done = drop.isSuccess || detach.isSuccess
  const changed = !done && !sameRoute(row, current)
  const busy = drop.isPending || detach.isPending
  const error = drop.error ?? detach.error ?? plan.error
  const refresh = () => void client.invalidateQueries()
  const remove = () => {
    if (app) {
      detach.mutate({ input, dryRun: false }, { onSuccess: refresh })
    } else {
      drop.mutate(row.domain, { onSuccess: refresh })
    }
  }

  return (
    <Shell
      title={t('remove.title', { domain: row.domain })}
      subtitle={t(app ? 'remove.appText' : 'remove.standaloneText', {
        app: row.app,
        target: row.target,
      })}
      onClose={onClose}
    >
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-lg bg-muted p-3 text-sm">
        <dt className="text-muted-foreground">{t('routes.domain')}</dt>
        <dd className="font-mono break-all">{row.domain}</dd>
        <dt className="text-muted-foreground">{t('remove.type')}</dt>
        <dd>{t(`routes.type.${row.type}`)}</dd>
        <dt className="text-muted-foreground">{t('routes.target')}</dt>
        <dd className="font-mono break-all">{row.target}</dd>
      </dl>
      {plan.data ? (
        <ul className="list-disc pl-5 text-sm">
          {plan.data.steps.map((step) => (
            <li key={step.id}>{step.detail}</li>
          ))}
        </ul>
      ) : null}
      <ul>
        {routeCommands(row, row.target, fronted)
          .filter((c) => c.id === 'remove')
          .map((item) => (
            <CommandLine key={item.id} item={item} />
          ))}
      </ul>
      <div aria-live="polite">
        {done ? (
          <p className="text-sm font-medium">
            {t('remove.done', { domain: row.domain })}
          </p>
        ) : changed ? (
          <p className="text-sm text-destructive">{t('remove.changed')}</p>
        ) : null}
      </div>
      {error ? <ApiErrorAlert error={error} /> : null}
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t(done ? 'close' : 'cancel')}
        </Button>
        {done ? null : (
          <Button
            variant="destructive"
            disabled={busy || changed || (app && !plan.data)}
            onClick={remove}
          >
            {t('routes.menu.remove')}
          </Button>
        )}
      </ModalFooter>
    </Shell>
  )
}

function EditDialog({
  row,
  record,
  onClose,
}: DialogProps & { record: StandaloneDomain | undefined }) {
  const { t } = useTranslation('proxyPage')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('edit.title', { domain: row.domain })}
      subtitle={
        record
          ? t('edit.current', {
              target: record.target_url || record.target,
            })
          : undefined
      }
    >
      {record ? (
        <StandaloneDomainForm initial={record} onSaved={onClose} />
      ) : (
        <div className="space-y-3 text-sm">
          <p>{t('edit.onDomainPage', { app: row.app })}</p>
          <Button
            render={
              <Link
                to="/domains/$domain"
                params={{ domain: row.domain }}
                search={{ app: row.app, tab: 'forwarding' }}
              />
            }
          >
            {t('edit.open')}
          </Button>
        </div>
      )}
    </ModalShell>
  )
}

export default function RouteDialogs({
  action,
  rows,
  standalone,
  fronted,
  onClose,
}: {
  action: RouteAction
  rows: RouteRow[]
  standalone: StandaloneDomain[]
  fronted: boolean
  onClose: () => void
}) {
  const { kind, row } = action
  // The record as first seen: an edit behind the dialog must not swap the form.
  const [record] = useState(() =>
    standalone.find((d) => d.domain === row.domain),
  )
  const props = { row, onClose }
  if (kind === 'check') {
    return <DomainDiagnoseDialog domain={row.domain} onClose={onClose} />
  }
  if (kind === 'renew') return <RenewDialog {...props} />
  if (kind === 'retry') return <RetryDialog {...props} />
  if (kind === 'edit') return <EditDialog {...props} record={record} />
  if (kind === 'remove') {
    return (
      <RemoveDialog
        {...props}
        fronted={fronted}
        current={rows.find((r) => r.domain === row.domain)}
      />
    )
  }
  return (
    <CommandsDialog
      {...props}
      fronted={fronted}
      target={record?.target_url || record?.target || row.target}
    />
  )
}

// ref: b6954be073a3
