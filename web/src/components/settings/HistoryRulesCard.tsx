import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatSize } from '@/lib/format'
import { usePreviewCleanup, useSetCleanupMode } from '../../queries/cleanup'
import { dbSpaceKey, type DBHistoryTable } from '../../queries/dbSpace'
import { formatRelative } from '../kit/formatRelative'

interface Rule {
  id: string
  days: number
  covered: boolean
  bytes: number
  tables: DBHistoryTable[]
}

function rulesOf(history: DBHistoryTable[]): Rule[] {
  const byId = new Map<string, Rule>()
  for (const h of history) {
    const rule = byId.get(h.target) ?? {
      id: h.target,
      days: h.days,
      covered: h.covered,
      bytes: 0,
      tables: [],
    }
    rule.bytes += h.bytes
    rule.tables.push(h)
    byId.set(h.target, rule)
  }
  return [...byId.values()].sort((a, b) => b.bytes - a.bytes)
}

// History the space report found, grouped by the cleanup rule that deletes it. A rule is
// turned on only from the dialog that shows what it would delete.
export default function HistoryRulesCard({
  history,
}: {
  history: DBHistoryTable[]
}) {
  const { t } = useTranslation('historyCleanup')
  const qc = useQueryClient()
  const preview = usePreviewCleanup()
  const setMode = useSetCleanupMode()
  const [selected, setSelected] = useState<Rule | null>(null)

  const rules = rulesOf(history)
  const uncovered = history.filter((h) => !h.covered)
  const uncoveredBytes = uncovered.reduce((sum, h) => sum + h.bytes, 0)
  const oldest = uncovered
    .flatMap((h) => (h.oldest ? [h.oldest] : []))
    .sort((a, b) => Date.parse(a) - Date.parse(b))[0]

  const title = (id: string) => {
    switch (id) {
      case 'data.failed_calls':
        return t('rules.failedCalls')
      case 'data.build_queue_history':
        return t('rules.buildQueue')
      case 'data.run_history':
        return t('rules.runHistory')
      case 'data.team_activity':
        return t('rules.teamActivity')
      default:
        return t('rules.usedLinks')
    }
  }
  const effect = (id: string, rows: number, days: number) =>
    id === 'data.failed_calls'
      ? t('effectFailedCalls', { rows, days })
      : t('effect', { rows, days })

  const open = (rule: Rule) => {
    setSelected(rule)
    preview.reset()
    if (rule.days > 0) preview.mutate({ id: rule.id, days: rule.days })
  }

  const turnOn = async (rule: Rule) => {
    try {
      await setMode.mutateAsync({ id: rule.id, mode: 'on' })
      await qc.invalidateQueries({ queryKey: dbSpaceKey })
      setSelected(null)
      toast.add({
        title: t('turnedOn', { rule: title(rule.id) }),
        type: 'success',
      })
    } catch (e) {
      toast.add({
        title: t('turnOnFailed'),
        description: e instanceof Error ? e.message : String(e),
        type: 'error',
      })
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        <p>
          {uncovered.length === 0
            ? t('allCovered')
            : t('uncovered', { size: formatSize(uncoveredBytes) })}
          {oldest ? ` ${t('oldest', { when: formatRelative(oldest) })}` : ''}
        </p>
        {rules.map((rule) => (
          <div
            key={rule.id}
            className="flex flex-wrap items-center justify-between gap-3"
          >
            <div className="min-w-0 flex-1 basis-48 space-y-1">
              <p className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{title(rule.id)}</span>
                <Badge variant={rule.covered ? 'default' : 'outline'}>
                  {rule.covered ? t('on') : t('off')}
                </Badge>
                <span className="text-muted-foreground tabular-nums">
                  {formatSize(rule.bytes)}
                </span>
              </p>
              <ul className="text-muted-foreground">
                {rule.tables.map((h) => (
                  <li key={h.table} className="break-words">
                    {t('tableLine', { table: h.table, rows: h.rows })}
                  </li>
                ))}
              </ul>
            </div>
            {!rule.covered && (
              <Button type="button" size="sm" onClick={() => open(rule)}>
                {t('preview')}
              </Button>
            )}
          </div>
        ))}
      </CardContent>
      <ModalShell
        size="sm"
        open={selected !== null}
        onOpenChange={(next) => {
          if (!next) setSelected(null)
        }}
        title={selected ? title(selected.id) : ''}
      >
        {selected && (
          <div className="space-y-2 text-sm">
            {selected.days === 0 && <p>{t('keepForever')}</p>}
            {preview.isPending && <p>{t('loading')}</p>}
            {preview.error && <p role="alert">{preview.error.message}</p>}
            {preview.data && (
              <>
                <p>{effect(selected.id, preview.data.rows, selected.days)}</p>
                <p className="text-muted-foreground">{t('compactNote')}</p>
              </>
            )}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => setSelected(null)}
              >
                {t('cancel')}
              </Button>
              <Button
                type="button"
                disabled={!preview.data || setMode.isPending}
                onClick={() => {
                  void turnOn(selected)
                }}
              >
                {t('turnOn')}
              </Button>
            </ModalFooter>
          </div>
        )}
      </ModalShell>
    </Card>
  )
}

// ref: b44ef2b9d11f
