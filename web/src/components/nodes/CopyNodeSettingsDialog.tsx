import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../../lib/format'
import {
  useCopyableSettings,
  useCopyNodeSettings,
} from '../../queries/nodeCopy'
import { useNodeResources } from '../../queries/nodeResources'
import { useNodeListOptional } from '../../queries/nodes'
import { LoadError } from '../LoadError'
import type { NodeResource } from '../../types/nodeDetail'
import { copyChanges, planCopy, type CopyRow } from './nodeCopyPlan'

function useValueText() {
  const { t } = useTranslation('nodeCopy')
  return (row: CopyRow, value: string | null) => {
    if (value === null) {
      return row.section === 'thresholds' ? t('default') : t('none')
    }
    if (row.section === 'thresholds') return `${value}%`
    if (row.section === 'reservations') {
      const [cpu, memory] = value.split('/')
      return t('reservation', {
        cpu: Number(cpu) / 1000,
        memory: formatBytes(Number(memory)),
      })
    }
    return value === '' ? t('noValue') : value
  }
}

function Rows({ rows }: Readonly<{ rows: CopyRow[] }>) {
  const { t } = useTranslation('nodeCopy')
  const text = useValueText()
  return (
    <ul className="divide-y rounded-md border" aria-label={t('changes')}>
      {rows.map((row) => (
        <li
          key={`${row.section}:${row.name}`}
          className="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2 text-sm"
        >
          <Badge variant="muted">{t(`section.${row.section}`)}</Badge>
          <span className="min-w-0 font-mono text-xs break-all">
            {row.section === 'thresholds'
              ? t(`threshold.${row.name}`)
              : row.name}
          </span>
          <span className="ml-auto text-xs break-all text-muted-foreground">
            {row.skip
              ? t(`skip.${row.skip}`)
              : t('change', {
                  before: text(row, row.before),
                  after: text(row, row.after),
                })}
          </span>
        </li>
      ))}
    </ul>
  )
}

export function CopyNodeSettingsDialog({
  target,
  onClose,
}: Readonly<{ target: NodeResource; onClose: () => void }>) {
  const { t } = useTranslation('nodeCopy')
  const ids = useId()
  const nodes = useNodeListOptional()
  const others = (nodes.data ?? []).filter((n) => n.id !== target.id)
  const [sourceId, setSourceId] = useState('')
  const [includeTaints, setIncludeTaints] = useState(false)
  const source = useCopyableSettings(sourceId)
  const current = useCopyableSettings(target.id)
  const resources = useNodeResources(target.id)
  // Unknown counts as busy, so a NoExecute taint is never added blind.
  const targetBusy = (resources.data?.resources.length ?? 1) > 0
  const copy = useCopyNodeSettings(target.id)

  const plan =
    source.data && current.data
      ? planCopy(source.data, current.data, { includeTaints, targetBusy })
      : null
  const count = plan ? copyChanges(plan) : 0
  const loading = sourceId !== '' && (source.isFetching || current.isFetching)
  const error = source.error ?? current.error
  const sourceName = others.find((n) => n.id === sourceId)?.name

  function apply() {
    copy.mutate(
      { sourceId, includeTaints, targetBusy },
      {
        onSuccess: (outcome) => {
          if (outcome.failures.length > 0) return
          toast.add({
            title: t('done', { count: outcome.copied, name: target.name }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="md"
      title={t('title', { name: target.name })}
      subtitle={t('subtitle')}
      focusBody
    >
      <div className="grid gap-4">
        {nodes.isLoadingError ? (
          <LoadError error={nodes.error} onRetry={() => void nodes.refetch()} />
        ) : !nodes.isPending && others.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('noOthers')}</p>
        ) : (
          <div className="grid gap-1.5">
            <label htmlFor={`${ids}-source`} className="text-sm font-medium">
              {t('source')}
            </label>
            <Select
              value={sourceId}
              onValueChange={(value) => {
                copy.reset()
                setSourceId(value ?? '')
              }}
            >
              <SelectTrigger id={`${ids}-source`} className="w-full">
                <SelectValue>{sourceName ?? t('pick')}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                {others.map((n) => (
                  <SelectItem key={n.id} value={n.id}>
                    {n.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={includeTaints}
            onCheckedChange={(on) => setIncludeTaints(on === true)}
          />
          {t('includeTaints')}
        </label>
        {error ? (
          <LoadError
            error={error}
            onRetry={() => {
              if (source.isError) void source.refetch()
              if (current.isError) void current.refetch()
            }}
          />
        ) : loading ? (
          <Skeleton className="h-20 w-full" />
        ) : plan && plan.rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('same')}</p>
        ) : plan ? (
          <Rows rows={plan.rows} />
        ) : null}
        {copy.data?.failures.map((f) => (
          <Alert key={f.section} variant="destructive" role="alert">
            <AlertDescription>
              {t('failed', {
                section: t(`section.${f.section}`),
                message: f.message,
              })}
            </AlertDescription>
          </Alert>
        ))}
        {copy.error ? (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{copy.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button
          type="button"
          disabled={count === 0 || loading || copy.isPending}
          onClick={apply}
        >
          {copy.isPending ? t('copying') : t('apply', { count })}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 236d694cc3e9
