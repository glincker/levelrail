import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  ReplaceGlassIcon,
  RotateCwGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
import {
  ownCertsQueryOptions,
  useRemoveOwnCert,
  usedBy,
  type OwnCert,
} from '../../queries/tlsLibrary'
import { IssuerLogo } from './CertHubBadges'
import { CertRequestPanel } from './CertRequestPanel'
import { CertRotateDialog } from './CertRotateDialog'
import {
  CertEmpty,
  ExpiryRing,
  NameChips,
  RowChip,
  RowMenu,
} from './CertRowParts'
import { CertTimeline } from './CertTimeline'
import { CertUsedBy } from './CertUsedBy'
import { DashboardCertAction } from './DashboardCertAction'
import {
  ROW_CLASS,
  HEALTH_TONE,
  healthOf,
  useExpiryWarnDays,
  type HealthFilter,
} from './certHealth'
import { OwnCertCoverageCard } from './OwnCertCoverageCard'
import { wildcardFirst } from './ownCertNames'
import { OwnCertUploadDialog } from './OwnCertUploadDialog'
import { OwnCertVersionsDialog } from './OwnCertVersionsDialog'
import { formatDay } from './trustedCaDates'
import { TruncatedText } from '@/components/ui/TruncatedText'

type Action = 'replace' | 'versions' | 'remove' | 'rotate' | 'rotateIssuer'

const rowId = (id: string) => `own-cert-${id}`

function CertRow({
  cert,
  warnDays,
  dashboardHost,
  onAction,
}: {
  cert: OwnCert
  warnDays: number | undefined
  dashboardHost: string | undefined
  onAction: (action: Action, cert: OwnCert) => void
}) {
  const { t, i18n } = useTranslation('ownCerts')
  const { t: tRotate } = useTranslation('certRotate')
  const hosts = cert.served_hosts ?? []
  const health = healthOf(cert.expired ? -1 : cert.days_left, warnDays)
  const used = usedBy(cert, dashboardHost)
  return (
    <li id={rowId(cert.id)} tabIndex={-1} data-list-row className={ROW_CLASS}>
      <IssuerLogo issuer={cert.issuer} />
      <div className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5">
        <TruncatedText
          as="span"
          text={cert.name}
          className="truncate text-sm font-medium text-foreground"
        />
        <NameChips names={wildcardFirst(cert.sans ?? [])} />
      </div>
      <span className="flex shrink-0 items-center gap-1.5">
        {hosts.length === 0 ? (
          <RowChip title={t('row.unusedHint')}>{t('row.unused')}</RowChip>
        ) : (
          <CertUsedBy
            hosts={hosts}
            dashboardHost={dashboardHost}
            label={
              used.dashboard
                ? used.apps > 0
                  ? t('row.usedByDashboardApps', { count: used.apps })
                  : t('row.usedByDashboard')
                : t('row.usedByApps', { count: used.apps })
            }
          />
        )}
        {cert.active_version > 1 ? (
          <RowChip title={t('columns.version')}>v{cert.active_version}</RowChip>
        ) : null}
      </span>
      <ExpiryRing
        notBefore={cert.not_before}
        notAfter={cert.not_after}
        days={cert.expired ? -1 : cert.days_left}
        tone={HEALTH_TONE[health]}
        label={
          cert.expired ? t('expired') : t('daysLeft', { count: cert.days_left })
        }
        date={formatDay(cert.not_after, i18n.language)}
      />
      <span className="ml-auto flex shrink-0 items-center gap-1">
        {!used.dashboard && !cert.expired ? (
          <DashboardCertAction
            certId={cert.id}
            certName={cert.name}
            suggestedDomain={dashboardHost}
            variant="ghost"
          />
        ) : null}
        <Button
          size="sm"
          variant={health === 'healthy' ? 'ghost' : 'outline'}
          writeAction
          aria-label={t('actions.replaceLabel', { name: cert.name })}
          onClick={() => {
            onAction('replace', cert)
          }}
        >
          <ReplaceGlassIcon size="1.1em" aria-hidden="true" />
          <span className="hidden md:inline">{t('actions.replace')}</span>
        </Button>
        <RowMenu label={t('row.more', { name: cert.name })}>
          <DropdownMenuItem
            onClick={() => {
              onAction('versions', cert)
            }}
          >
            <ClockGlassIcon size="1.3em" aria-hidden="true" />
            {t('actions.versions')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              onAction('rotate', cert)
            }}
          >
            <RotateCwGlassIcon size="1.3em" aria-hidden="true" />
            {tRotate('menu.rotate')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              onAction('rotateIssuer', cert)
            }}
          >
            <RotateCwGlassIcon size="1.3em" aria-hidden="true" />
            {tRotate('menu.rotateIssuer')}
          </DropdownMenuItem>
          <DropdownMenuItem
            className="text-tone-danger"
            onClick={() => {
              onAction('remove', cert)
            }}
          >
            <TrashGlassIcon size="1.3em" aria-hidden="true" />
            {t('actions.remove')}
          </DropdownMenuItem>
        </RowMenu>
      </span>
    </li>
  )
}

export function OwnCertPanel({
  health,
  onHealth,
  onUpload,
}: {
  health: HealthFilter | null
  onHealth: (next: HealthFilter | null) => void
  onUpload: () => void
}) {
  const { t } = useTranslation('ownCerts')
  const list = useQuery(ownCertsQueryOptions())
  const remove = useRemoveOwnCert()
  const warnDays = useExpiryWarnDays()
  const [open, setOpen] = useState<{ action: Action; cert: OwnCert } | null>(
    null,
  )
  const readOnly = list.error instanceof ApiError && list.error.status === 403
  const items = list.data?.items ?? []
  const healthOfCert = (c: OwnCert) =>
    healthOf(c.expired ? -1 : c.days_left, warnDays)
  const visible = items.filter((c) =>
    health === null
      ? true
      : health === 'unused'
        ? (c.served_hosts ?? []).length === 0
        : healthOfCert(c) === health,
  )
  const close = () => {
    setOpen(null)
    remove.reset()
  }
  const focusRow = (id: string) => {
    const el = document.getElementById(rowId(id))
    el?.scrollIntoView({ block: 'nearest' })
    el?.focus()
  }

  return (
    <div className="space-y-3">
      {readOnly ? (
        <p className="rounded-lg border border-border bg-card px-4 py-3 text-sm">
          {t('readOnly')}
        </p>
      ) : list.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('loading')}
        </p>
      ) : list.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3">
          <span className="text-sm text-tone-danger">{t('loadError')}</span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => void list.refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      ) : items.length === 0 ? (
        <>
          <CertEmpty
            title={t('emptyTitle')}
            body={`${t('empty')} ${t('offline')}`}
            action={
              <Button size="sm" writeAction onClick={onUpload}>
                <UploadGlassIcon size="1.1em" aria-hidden="true" />
                {t('upload.open')}
              </Button>
            }
          />
          <CertRequestPanel />
        </>
      ) : (
        <>
          <CertTimeline
            items={items.map((c) => ({
              id: c.id,
              name: c.name,
              notAfter: c.not_after,
              days: c.expired ? -1 : c.days_left,
              health: healthOfCert(c),
            }))}
            unused={
              items.filter((c) => (c.served_hosts ?? []).length === 0).length
            }
            active={health}
            onFilter={onHealth}
            onOpen={focusRow}
            fix={(item) => {
              const cert = items.find((c) => c.id === item.id)
              return cert ? (
                <Button
                  size="xs"
                  variant="outline"
                  writeAction
                  onClick={() => {
                    setOpen({ action: 'replace', cert })
                  }}
                >
                  {t('actions.replace')}
                </Button>
              ) : null
            }}
          />
          {visible.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
              {t('row.noMatch')}
            </p>
          ) : (
            <ul
              aria-label={t('row.listLabel')}
              className={cn(
                'divide-y divide-border rounded-lg border border-border bg-card',
              )}
            >
              {visible.map((c) => (
                <CertRow
                  dashboardHost={list.data?.dashboard_host}
                  key={c.id}
                  cert={c}
                  warnDays={warnDays}
                  onAction={(action, cert) => {
                    setOpen({ action, cert })
                  }}
                />
              ))}
            </ul>
          )}
          <div className="grid grid-cols-1 gap-3 *:min-w-0 xl:grid-cols-2">
            <CertRequestPanel />
            <OwnCertCoverageCard />
          </div>
        </>
      )}
      <OwnCertUploadDialog
        open={open?.action === 'replace'}
        target={open?.action === 'replace' ? open.cert : null}
        onOpenChange={(next) => {
          if (!next) close()
        }}
      />
      <OwnCertVersionsDialog
        cert={open?.action === 'versions' ? open.cert : null}
        onClose={close}
      />
      <CertRotateDialog
        selection={
          open?.action === 'rotate'
            ? { library: [open.cert.id] }
            : open?.action === 'rotateIssuer' && open.cert.issuer
              ? { issuer: open.cert.issuer }
              : null
        }
        onClose={close}
      />
      <ConfirmDialog
        open={open?.action === 'remove'}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        tone="destructive"
        title={t('remove.title', { name: open?.cert.name ?? '' })}
        description={
          open?.cert.served_hosts?.length
            ? `${t('remove.description')} ${t('remove.serves', { hosts: open.cert.served_hosts.join(', ') })}`
            : t('remove.description')
        }
        confirmLabel={t('actions.remove')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!open) return
          remove.mutate(open.cert.id, {
            onSuccess: () => {
              toast.add({ title: t('remove.done'), type: 'success' })
              close()
            },
          })
        }}
      />
    </div>
  )
}

// ref: de992174621b
