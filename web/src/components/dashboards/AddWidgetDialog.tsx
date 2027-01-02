import { useState } from 'react'
import { rememberChoice, useDefaultChoice } from '../../hooks/useDefaultChoice'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { LoadError } from '@/components/LoadError'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  isDashboardMetric,
  isHttpUrl,
  metricsFor,
  newWidgetId,
  WIDGET_TARGETS,
  WIDGET_TYPES,
} from '@/lib/dashboardGrid'
import { useAppListOptional } from '@/queries/apps'
import { QueryWidgetFields } from './QueryWidget'
import { useDatabases } from '@/queries/databases'
import { useNodeListOptional } from '@/queries/nodes'
import type {
  DashboardWidget,
  TargetKind,
  WidgetType,
} from '@/types/dashboards'

function useTargets(kind: TargetKind | undefined) {
  const apps = useAppListOptional()
  const nodes = useNodeListOptional()
  const dbs = useDatabases()
  const query =
    kind === 'app'
      ? apps
      : kind === 'node'
        ? nodes
        : kind === 'database'
          ? dbs
          : undefined
  return {
    names: (query?.data ?? []).map((item) => item.name),
    empty: query?.data?.length === 0,
    failed: query !== undefined && query.isError && query.data === undefined,
    error: query?.error,
    retry: () => void query?.refetch(),
  }
}

/** Picks a widget type, what it reads from, and a metric or log filter where that applies. */
export function AddWidgetDialog({
  open,
  onOpenChange,
  existing,
  onAdd,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  existing: readonly DashboardWidget[]
  onAdd: (w: DashboardWidget) => void
}) {
  const { t } = useTranslation('dashboards')
  const [type, setType] = useState<WidgetType>('metric_chart')
  const kinds = WIDGET_TARGETS[type]
  const [pickedKind, setPickedKind] = useState<TargetKind>('app')
  const kind = kinds
    ? kinds.includes(pickedKind)
      ? pickedKind
      : kinds[0]
    : undefined
  const [name, setName] = useState('')
  const [metric, setMetric] = useState('cpu_percent')
  const [query, setQuery] = useState('')
  const [savedQuery, setSavedQuery] = useState('')
  const [chart, setChart] = useState('line')
  const [linkTitle, setLinkTitle] = useState('')
  const [linkUrl, setLinkUrl] = useState('')
  const targets = useTargets(kind)
  const { names } = targets
  const needsTarget = kind !== undefined
  useDefaultChoice(
    'widgetTarget',
    names.map((id) => ({ id })),
    name,
    setName,
    open && needsTarget,
  )
  const isLink = type === 'link'
  const canAdd = isLink
    ? linkTitle.trim() !== '' && isHttpUrl(linkUrl.trim())
    : (!needsTarget || name !== '') &&
      (type !== 'saved_query' || savedQuery !== '')

  function submit() {
    const w: DashboardWidget = {
      id: newWidgetId(existing, type),
      type,
      size: type === 'log_tail' ? 'L' : isLink ? 'S' : 'M',
    }
    if (isLink) {
      w.title = linkTitle.trim()
      w.url = linkUrl.trim()
    }
    if (kind) w.target = { kind, name }
    if (type === 'metric_chart') {
      w.metric =
        kind && metricsFor(kind).includes(metric) ? metric : 'cpu_percent'
    }
    if (type === 'log_tail' && query.trim()) w.query = query.trim()
    if (type === 'saved_query') {
      w.query = savedQuery
      w.metric = chart
    }
    if (needsTarget) rememberChoice('widgetTarget', name)
    if (type === 'saved_query') rememberChoice('widgetQuery', savedQuery)
    onAdd(w)
    onOpenChange(false)
    setName('')
    setQuery('')
    setSavedQuery('')
    setLinkTitle('')
    setLinkUrl('')
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('add.title')}
      subtitle={t('add.description')}
      focusBody
    >
      <div className="grid gap-4">
        <div className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="widget-type">{t('add.type')}</Label>
            <Select
              value={type}
              onValueChange={(v) => {
                if (v) {
                  setType(v)
                  setName('')
                  setSavedQuery('')
                }
              }}
            >
              <SelectTrigger id="widget-type" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {WIDGET_TYPES.map((wt) => (
                  <SelectItem key={wt} value={wt}>
                    {t(`widget.type.${wt}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {kinds && kinds.length > 1 ? (
            <div className="space-y-1.5">
              <Label htmlFor="widget-kind">{t('add.kind')}</Label>
              <Select
                value={kind}
                onValueChange={(v) => {
                  if (v) {
                    setPickedKind(v)
                    setName('')
                  }
                }}
              >
                <SelectTrigger id="widget-kind" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {kinds.map((k) => (
                    <SelectItem key={k} value={k}>
                      {t(`kind.${k}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : null}
          {needsTarget ? (
            <div className="space-y-1.5">
              <Label htmlFor="widget-target">{t('add.target')}</Label>
              <Select
                value={name}
                onValueChange={(v) => {
                  if (v) {
                    setName(v)
                    setSavedQuery('')
                  }
                }}
              >
                <SelectTrigger id="widget-target" className="w-full">
                  <SelectValue placeholder={t('add.targetPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {names.map((n) => (
                    <SelectItem key={n} value={n}>
                      {n}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {targets.empty ? (
                <p className="text-xs text-muted-foreground">
                  {t('add.noTargets')}
                </p>
              ) : null}
              {targets.failed ? (
                <LoadError error={targets.error} onRetry={targets.retry} />
              ) : null}
            </div>
          ) : null}
          {type === 'saved_query' && name !== '' ? (
            <QueryWidgetFields
              database={name}
              queryId={savedQuery}
              chart={chart}
              onQuery={setSavedQuery}
              onChart={setChart}
            />
          ) : null}
          {type === 'metric_chart' && kind ? (
            <div className="space-y-1.5">
              <Label htmlFor="widget-metric">{t('add.metric')}</Label>
              <Select
                value={metric}
                onValueChange={(v) => {
                  if (v) setMetric(v)
                }}
              >
                <SelectTrigger id="widget-metric" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {metricsFor(kind).map((m) => (
                    <SelectItem key={m} value={m}>
                      {isDashboardMetric(m) ? t(`metric.${m}`) : m}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : null}
          {isLink ? (
            <>
              <div className="space-y-1.5">
                <Label htmlFor="widget-link-title">{t('add.linkTitle')}</Label>
                <Input
                  id="widget-link-title"
                  value={linkTitle}
                  maxLength={80}
                  onChange={(e) => setLinkTitle(e.target.value)}
                  placeholder={t('add.linkTitlePlaceholder')}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="widget-link-url">{t('add.linkUrl')}</Label>
                <Input
                  id="widget-link-url"
                  type="url"
                  value={linkUrl}
                  maxLength={2048}
                  onChange={(e) => setLinkUrl(e.target.value)}
                  placeholder="https://"
                />
              </div>
            </>
          ) : null}
          {type === 'log_tail' ? (
            <div className="space-y-1.5">
              <Label htmlFor="widget-query">{t('add.query')}</Label>
              <Input
                id="widget-query"
                value={query}
                maxLength={256}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('add.queryPlaceholder')}
              />
            </div>
          ) : null}
        </div>
        <ModalFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button disabled={!canAdd} onClick={submit}>
            {t('add.submit')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
