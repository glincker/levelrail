import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '../../lib/formatDate'
import {
  useAcceptNodeBaseline,
  useNodeBaseline,
  type NodeBaselineSection,
} from '../../queries/nodeBaseline'

const GROUPS = ['added', 'removed', 'changed'] as const

export default function NodeBaselineCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes')
  const { data, error, refetch } = useNodeBaseline(nodeId)
  const accept = useAcceptNodeBaseline(nodeId)
  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('baseline.title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data) return null
  const note = (s: NodeBaselineSection, item: string) => {
    const d = s.details?.find((x) => x.item === item)
    if (!d) return null
    return d.options_changed
      ? t('baseline.optionsChanged')
      : `${d.old ?? ''} -> ${d.new ?? ''}`
  }
  const differing = (s: NodeBaselineSection) =>
    !s.readable || GROUPS.some((g) => s[g]?.length)
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('baseline.title')}</CardTitle>
        {data.pending ? (
          <Button
            size="sm"
            disabled={accept.isPending}
            onClick={() => {
              accept.mutate(data.revision, {
                onSuccess: () => {
                  toast.add({ title: t('baseline.done'), type: 'success' })
                },
                onError: (error) => {
                  toast.add({ title: error.message, type: 'error' })
                },
              })
            }}
          >
            {t('baseline.accept')}
          </Button>
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-col gap-3 text-sm">
        <p className="text-muted-foreground">
          {data.accepted_at
            ? t('baseline.acceptedBy', {
                when: formatDateTime(new Date(data.accepted_at)),
                who: data.accepted_by,
              })
            : t('baseline.never')}
        </p>
        <p className="text-muted-foreground">
          {t('baseline.snapshot', {
            when: formatDateTime(new Date(data.snapshot_at)),
          })}
        </p>
        {data.sections.filter(differing).map((s) => (
          <div key={s.section}>
            <p className="font-medium">{s.section}</p>
            {s.readable ? null : (
              <p className="text-muted-foreground">
                {t(
                  s.keeps_previous
                    ? 'baseline.keptPrevious'
                    : 'baseline.unreadable',
                )}
              </p>
            )}
            <ul className="max-h-48 overflow-y-auto">
              {GROUPS.flatMap((g) =>
                (s[g] ?? []).map((item) => (
                  <li key={`${g}:${item}`} className="flex flex-wrap gap-2">
                    <span className="text-xs text-muted-foreground uppercase">
                      {t(`baseline.${g}`)}
                    </span>
                    <span className="font-mono text-xs break-all">{item}</span>
                    <span className="text-xs break-all">{note(s, item)}</span>
                  </li>
                )),
              )}
            </ul>
          </div>
        ))}
        {data.accepted_at && !data.sections.some(differing) ? (
          <p>{t('baseline.same')}</p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 5cc3a9d13c5b
