import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  FingerprintPatternGlassIcon,
  PlusGlassIcon,
  ShieldCheckGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import {
  trustedCasQueryOptions,
  useRemoveTrustedCa,
  type TrustedCa,
} from '../../queries/trustedCas'
import { CertEmpty, ExpiryRing, RowChip, RowMenu } from './CertRowParts'
import { CertTimeline } from './CertTimeline'
import {
  ROW_CLASS,
  HEALTH_TONE,
  healthOf,
  useExpiryWarnDays,
  type HealthFilter,
} from './certHealth'
import { daysLeft, formatDay } from './trustedCaDates'
import { TrustSettingsCard } from './TrustSettingsCard'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const caRowId = (id: string) => `trusted-ca-${id}`

function CaRow({
  ca,
  warnDays,
  onRemove,
}: {
  ca: TrustedCa
  warnDays: number | undefined
  onRemove: (ca: TrustedCa) => void
}) {
  const { t, i18n } = useTranslation('trustedCas')
  const days = daysLeft(ca.not_after)
  const health = healthOf(days, warnDays)
  return (
    <li id={caRowId(ca.id)} tabIndex={-1} data-list-row className={ROW_CLASS}>
      <span className="inline-flex size-5 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <ShieldCheckGlassIcon size="0.9em" aria-hidden="true" />
      </span>
      <div className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5">
        <TruncatedText
          as="span"
          text={ca.name}
          className="truncate text-sm font-medium text-foreground"
        />
        <span className="truncate text-xs text-muted-foreground">
          <ClipReveal text={ca.subject} />
          {ca.subject}
        </span>
      </div>
      <span className="flex shrink-0 items-center gap-1.5">
        <RowChip title={`${t('columns.fingerprint')}: ${ca.fingerprint}`}>
          <FingerprintPatternGlassIcon size="1em" aria-hidden="true" />
          <span className="font-mono">{ca.fingerprint.slice(0, 8)}</span>
        </RowChip>
        <span
          className="hidden max-w-32 truncate text-xs text-muted-foreground lg:inline"
          title={`${t('columns.addedBy')}: ${ca.created_by}`}
        >
          {ca.created_by}
        </span>
      </span>
      <ExpiryRing
        notAfter={ca.not_after}
        days={days}
        tone={HEALTH_TONE[health]}
        label={days < 0 ? t('expired') : t('daysLeft', { count: days })}
        date={formatDay(ca.not_after, i18n.language)}
      />
      <span className="ml-auto flex shrink-0 items-center">
        <RowMenu label={t('rowMore', { name: ca.name })}>
          <DropdownMenuItem
            className="text-tone-danger"
            onClick={() => {
              onRemove(ca)
            }}
          >
            <TrashGlassIcon size="1.3em" aria-hidden="true" />
            {t('remove.action')}
          </DropdownMenuItem>
        </RowMenu>
      </span>
    </li>
  )
}

export function TrustedCaPanel({
  health,
  onHealth,
  onAdd,
}: {
  health: HealthFilter | null
  onHealth: (next: HealthFilter | null) => void
  onAdd: () => void
}) {
  const { t } = useTranslation('trustedCas')
  const list = useQuery(trustedCasQueryOptions())
  const remove = useRemoveTrustedCa()
  const warnDays = useExpiryWarnDays()
  const [removing, setRemoving] = useState<TrustedCa | null>(null)
  const readOnly = list.error instanceof ApiError && list.error.status === 403
  const anchors = list.data?.anchors ?? []
  const healthOfCa = (ca: TrustedCa) =>
    healthOf(daysLeft(ca.not_after), warnDays)
  const visible = anchors.filter(
    (ca) => health === null || health === 'unused' || healthOfCa(ca) === health,
  )
  const focusRow = (id: string) => {
    const el = document.getElementById(caRowId(id))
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
      ) : anchors.length === 0 ? (
        <CertEmpty
          title={t('emptyTitle')}
          body={t('empty')}
          action={
            <Button size="sm" writeAction onClick={onAdd}>
              <PlusGlassIcon size="1.1em" aria-hidden="true" />
              {t('add.open')}
            </Button>
          }
        />
      ) : (
        <>
          <CertTimeline
            items={anchors.map((ca) => ({
              id: ca.id,
              name: ca.name,
              notAfter: ca.not_after,
              days: daysLeft(ca.not_after),
              health: healthOfCa(ca),
            }))}
            active={health}
            onFilter={onHealth}
            onOpen={focusRow}
          />
          {visible.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
              {t('noMatch')}
            </p>
          ) : (
            <ul
              aria-label={t('listLabel')}
              className="divide-y divide-border rounded-lg border border-border bg-card"
            >
              {visible.map((ca) => (
                <CaRow
                  key={ca.id}
                  ca={ca}
                  warnDays={warnDays}
                  onRemove={setRemoving}
                />
              ))}
            </ul>
          )}
        </>
      )}
      {readOnly ? null : <TrustSettingsCard />}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (open) return
          setRemoving(null)
          remove.reset()
        }}
        tone="destructive"
        title={t('remove.title', { name: removing?.name ?? '' })}
        description={t('remove.description')}
        confirmLabel={t('remove.action')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!removing) return
          remove.mutate(removing.id, {
            onSuccess: () => {
              toast.add({ title: t('remove.done'), type: 'success' })
              setRemoving(null)
            },
          })
        }}
      />
    </div>
  )
}

// ref: 3c619927a92e
