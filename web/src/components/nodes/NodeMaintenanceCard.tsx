import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon, WrenchGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDateTime } from '@/lib/formatDate'
import {
  useCreateNodeMaintenance,
  useDeleteNodeMaintenance,
  useFleetMaintenance,
  useNodeMaintenance,
} from '../../queries/nodeMaintenance'
import { useNodeListOptional } from '../../queries/nodes'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { overlappingNodeIds, type CandidateWindow } from './maintenanceOverlap'

const MAX_DAYS_KEY = 'nodes.maintenance_max_days'
const DEFAULT_LENGTH_MS = 2 * 60 * 60 * 1000

// datetime-local wants local time without a zone suffix.
function toLocalInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

// Two servers down at once can leave apps with nowhere to move.
function OverlapNote({
  nodeId,
  ...candidate
}: Readonly<CandidateWindow & { nodeId: string }>) {
  const { t } = useTranslation('nodeMaintenance')
  const fleet = useFleetMaintenance()
  const nodes = useNodeListOptional()
  const names = overlappingNodeIds(candidate, fleet.data ?? [], nodeId).map(
    (id) => nodes.data?.find((n) => n.id === id)?.name ?? id,
  )
  if (names.length === 0) return null
  return (
    <p role="status" className="text-sm text-tone-warning">
      {t('overlap', { count: names.length, names: names.join(', ') })}
    </p>
  )
}

/** NodeMaintenanceCard schedules maintenance windows that cordon a node and optionally drain it. */
export function NodeMaintenanceCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodeMaintenance')
  const ids = useId()
  const { can } = useAbilities()
  const canChange = can('root')
  const list = useNodeMaintenance(nodeId)
  const create = useCreateNodeMaintenance(nodeId)
  const remove = useDeleteNodeMaintenance(nodeId)
  const settings = useRuntimeSettings([MAX_DAYS_KEY])
  const maxDays = settings.data?.settings.find(
    (s) => s.key === MAX_DAYS_KEY,
  )?.value
  const [start, setStart] = useState(() => toLocalInput(new Date()))
  const [end, setEnd] = useState(() =>
    toLocalInput(new Date(Date.now() + DEFAULT_LENGTH_MS)),
  )
  const [reason, setReason] = useState('')
  const [weekly, setWeekly] = useState(false)
  const [drain, setDrain] = useState(false)

  const ready = start !== '' && end !== ''

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (!canChange || !ready) return
    create.mutate(
      {
        starts_at: new Date(start).toISOString(),
        ends_at: new Date(end).toISOString(),
        reason: reason.trim(),
        weekly,
        drain,
      },
      {
        onSuccess: () => {
          setReason('')
        },
      },
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <WrenchGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('description')}
          {maxDays === undefined
            ? ''
            : ` ${t('maxDays', { count: Number(maxDays) })}`}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {list.isPending ? (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        ) : list.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {list.error.message}
          </p>
        ) : list.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ul className="divide-y rounded-md border">
            {list.data.map((w) => (
              <li
                key={w.id}
                className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
              >
                <Badge variant={w.state === 'active' ? 'warning' : 'muted'}>
                  {w.state === 'active'
                    ? t('state.active')
                    : t('state.pending')}
                </Badge>
                <span>
                  {formatDateTime(new Date(w.starts_at))}
                  {' - '}
                  {formatDateTime(new Date(w.ends_at))}
                </span>
                {w.weekly ? <Badge variant="info">{t('weekly')}</Badge> : null}
                {w.drain ? <Badge variant="accent">{t('drain')}</Badge> : null}
                {w.reason ? (
                  <span className="text-muted-foreground">{w.reason}</span>
                ) : null}
                {canChange ? (
                  <ConfirmAction
                    title={t('deleteTitle')}
                    consequences={[t('deleteConsequence')]}
                    confirmLabel={t('delete')}
                    pending={remove.isPending}
                    error={remove.isError ? remove.error.message : null}
                    onOpenChange={() => {
                      remove.reset()
                    }}
                    onConfirm={(close) => {
                      remove.mutate(w.id, { onSuccess: close })
                    }}
                    trigger={(open) => (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="ml-auto"
                        aria-label={t('deleteLabel')}
                        onClick={open}
                      >
                        <TrashGlassIcon className="size-4" aria-hidden="true" />
                      </Button>
                    )}
                  />
                ) : null}
              </li>
            ))}
          </ul>
        )}
        {canChange ? (
          <form
            onSubmit={onSubmit}
            aria-label={t('addTitle')}
            className="flex flex-wrap items-end gap-3"
          >
            <div className="flex flex-col gap-1">
              <Label htmlFor={`${ids}-start`}>{t('start')}</Label>
              <Input
                id={`${ids}-start`}
                type="datetime-local"
                value={start}
                onChange={(e) => {
                  setStart(e.target.value)
                }}
              />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor={`${ids}-end`}>{t('end')}</Label>
              <Input
                id={`${ids}-end`}
                type="datetime-local"
                value={end}
                onChange={(e) => {
                  setEnd(e.target.value)
                }}
              />
            </div>
            <div className="flex min-w-40 flex-1 flex-col gap-1">
              <Label htmlFor={`${ids}-reason`}>{t('reason')}</Label>
              <Input
                id={`${ids}-reason`}
                value={reason}
                maxLength={200}
                placeholder={t('phReason')}
                onChange={(e) => {
                  setReason(e.target.value)
                }}
              />
            </div>
            <div className="flex items-center gap-2 pb-2">
              <Switch
                id={`${ids}-weekly`}
                checked={weekly}
                onCheckedChange={setWeekly}
              />
              <Label htmlFor={`${ids}-weekly`}>{t('weekly')}</Label>
            </div>
            <div className="flex items-center gap-2 pb-2">
              <Switch
                id={`${ids}-drain`}
                checked={drain}
                onCheckedChange={setDrain}
              />
              <Label htmlFor={`${ids}-drain`}>{t('drain')}</Label>
            </div>
            <Button
              type="submit"
              size="sm"
              disabled={!ready || create.isPending}
            >
              {create.isPending ? t('adding') : t('add')}
            </Button>
          </form>
        ) : (
          <p className="text-xs text-muted-foreground">{t('needAbility')}</p>
        )}
        {canChange && ready ? (
          <OverlapNote
            nodeId={nodeId}
            start={new Date(start).getTime()}
            end={new Date(end).getTime()}
            weekly={weekly}
          />
        ) : null}
        {create.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {create.error.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: f8be6a5c1578
