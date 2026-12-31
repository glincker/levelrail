import { useState, type ReactNode } from 'react'
import {
  PlusGlassIcon,
  SnowflakeGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { LoadError } from './LoadError'
import { ApiError } from '../lib/apiError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { HelpLink } from '@/components/HelpLink'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useDeployFreezeOptional,
  useSetDeployFreeze,
  type FreezeWindow,
} from '../queries/deployFreeze'
import { useTranslation } from 'react-i18next'
import { EMPTY_WINDOW } from './deployFreezeWindow'
import { formatDateTime } from '@/lib/formatDate'

interface FreezeWindowLabels {
  cron: string
  duration: string
  timezone: string
  reason: string
  remove: (n: number) => string
}

// The window editor rows, shared with the fleet-wide freeze card.
export function FreezeWindowFields({
  windows,
  onChange,
  idPrefix = 'freeze',
  labels,
  renderRemove,
}: {
  windows: FreezeWindow[]
  onChange: (next: FreezeWindow[]) => void
  idPrefix?: string
  labels?: FreezeWindowLabels
  renderRemove?: (window: FreezeWindow, index: number) => ReactNode
}) {
  const { t } = useTranslation('deployFreezes')
  const text: FreezeWindowLabels = labels ?? {
    cron: t('app.cron'),
    duration: t('app.duration'),
    timezone: t('app.timezone'),
    reason: t('app.reason'),
    remove: (n) => t('app.remove', { n }),
  }
  const update = (i: number, patch: Partial<FreezeWindow>) => {
    onChange(windows.map((w, j) => (j === i ? { ...w, ...patch } : w)))
  }

  return (
    <ul className="space-y-3">
      {windows.map((w, i) => (
        <li
          key={w.id ?? `new-${i}`}
          className="grid grid-cols-1 gap-2 rounded-md border border-border p-3 sm:grid-cols-[1fr_7rem_10rem_1fr_auto] sm:items-end"
        >
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-cron-${i}`}>
              {text.cron}
            </FieldLabel>
            <Input
              id={`${idPrefix}-cron-${i}`}
              className="font-mono"
              value={w.cron}
              onChange={(e) => update(i, { cron: e.target.value })}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-duration-${i}`}>
              {text.duration}
            </FieldLabel>
            <Input
              id={`${idPrefix}-duration-${i}`}
              className="font-mono"
              value={w.duration}
              onChange={(e) => update(i, { duration: e.target.value })}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-tz-${i}`}>
              {text.timezone}
            </FieldLabel>
            <Input
              id={`${idPrefix}-tz-${i}`}
              value={w.timezone ?? ''}
              placeholder="UTC"
              onChange={(e) => update(i, { timezone: e.target.value })}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${idPrefix}-reason-${i}`}>
              {text.reason}
            </FieldLabel>
            <Input
              id={`${idPrefix}-reason-${i}`}
              value={w.reason ?? ''}
              onChange={(e) => update(i, { reason: e.target.value })}
            />
          </Field>
          {renderRemove ? (
            renderRemove(w, i)
          ) : (
            <Button
              variant="outline"
              size="sm"
              aria-label={text.remove(i + 1)}
              onClick={() => onChange(windows.filter((_, j) => j !== i))}
            >
              <TrashGlassIcon className="size-5" />
            </Button>
          )}
        </li>
      ))}
    </ul>
  )
}

// DeployFreezeCard edits an app's deploy freeze windows. While a window is
// active, webhook and pipeline deploys are held and released when it ends;
// manual deploys need an explicit override with a reason.
export function DeployFreezeCard({ appName }: { appName: string }) {
  const { t } = useTranslation('deployFreezes')
  const freeze = useDeployFreezeOptional(appName)
  const save = useSetDeployFreeze(appName)
  const [draft, setDraft] = useState<FreezeWindow[] | null>(null)

  if (freeze.isPending) return <CardSkeleton titleWidth="w-40" rows={2} />
  // Hidden only for 403 and 501: any other failure could hide an active freeze.
  if (freeze.isError && !freeze.data) {
    const quiet =
      freeze.error instanceof ApiError &&
      (freeze.error.status === 403 || freeze.error.status === 501)
    return quiet ? null : (
      <LoadError
        title={t('app.title')}
        error={freeze.error}
        onRetry={() => void freeze.refetch()}
      />
    )
  }
  if (!freeze.data) return null
  const windows = draft ?? freeze.data.windows
  const status = freeze.data.status

  const onSave = () => {
    save.mutate(windows, {
      onSuccess: () => {
        setDraft(null)
        toast.add({ title: t('app.saved'), type: 'success' })
      },
      onError: (error) => {
        toast.add({
          title: t('app.saveFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <SnowflakeGlassIcon className="size-5 text-muted-foreground" />
          {t('app.title')}
          {status.frozen ? (
            <Badge variant="warning">
              {status.until
                ? t('app.frozenUntil', {
                    until: formatDateTime(new Date(status.until)),
                  })
                : t('app.frozen')}
            </Badge>
          ) : (
            <Badge variant="muted">{t('app.open')}</Badge>
          )}
          <HelpLink
            path="/deploy-safety#freeze-windows"
            label={t('app.guide')}
          />
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('app.intro')}</p>

        {windows.length === 0 ? (
          <p className="text-sm text-muted-foreground italic">
            {t('app.empty')}
          </p>
        ) : (
          <FreezeWindowFields windows={windows} onChange={setDraft} />
        )}

        {freeze.data.inherited && freeze.data.inherited.length > 0 ? (
          <div className="text-sm text-muted-foreground">
            <p className="font-medium text-foreground">{t('app.inherited')}</p>
            <ul className="mt-1 space-y-1">
              {freeze.data.inherited.map((w) => (
                <li key={w.id} className="font-mono text-xs">
                  {t('global.summary', {
                    cron: w.cron,
                    duration: w.duration,
                    zone: w.timezone || 'UTC',
                  })}
                  {w.reason ? ` · ${w.reason}` : ''}
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setDraft([...windows, { ...EMPTY_WINDOW }])}
          >
            <PlusGlassIcon className="size-5" data-icon="inline-start" />
            {t('app.addWindow')}
          </Button>
          <Button
            size="sm"
            onClick={onSave}
            disabled={draft === null || save.isPending}
          >
            {save.isPending ? t('app.saving') : t('app.save')}
          </Button>
          {draft !== null ? (
            <Button variant="ghost" size="sm" onClick={() => setDraft(null)}>
              {t('app.discard')}
            </Button>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}
