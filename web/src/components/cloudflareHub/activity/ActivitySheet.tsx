import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import {
  useActivityDetail,
  type ActivityItem,
} from '../../../queries/cloudflareActivity'
import {
  actionKey,
  detailRows,
  diffOf,
  isRequestCode,
  STATUS_VARIANT,
  type OpenArea,
  tabForArea,
} from './activityModel'

export function ActivitySheet({
  item,
  onClose,
  onOpenTab,
}: Readonly<{
  item: ActivityItem
  onClose: () => void
  onOpenTab?: (id: string) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const q = useActivityDetail(item.id)
  const key = actionKey(item.action)
  const detail = q.data?.detail ?? {}
  const diff = diffOf(detail)
  const tab = tabForArea(item.area)
  const rows: [string, string][] = [
    [t('activity.col.time'), formatDateTime(item.at)],
    [t('activity.col.actor'), item.actor.name],
    [t('activity.sheet.source'), t(`activity.source.${item.source}`)],
    [t('activity.col.target'), item.target],
    // A request summary only repeats the method, path and target.
    [
      t('activity.sheet.summary'),
      isRequestCode(item.action) ? '' : item.summary,
    ],
    ...detailRows(detail),
  ]
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>
            {key ? t(`activity.action.${key}`) : item.action}
          </SheetTitle>
          <SheetDescription>
            <Badge variant={STATUS_VARIANT[item.status] ?? 'muted'}>
              {t(`activity.status.${item.status}`)}
            </Badge>
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <dl className="grid gap-1 text-xs">
            {rows
              .filter(([, v]) => v !== '')
              .map(([k, v]) => (
                <div key={k} className="grid gap-x-3 sm:grid-cols-[8rem_1fr]">
                  <dt className="text-muted-foreground">{k}</dt>
                  <dd className="font-mono break-all">{v}</dd>
                </div>
              ))}
          </dl>
          {q.isPending ? <TableSkeleton columnCount={2} /> : null}
          {q.isError ? (
            <p role="alert" className="text-xs text-destructive">
              {t('activity.detailError')}
            </p>
          ) : null}
          {diff.length > 0 ? (
            <section className="grid gap-1">
              <h3 className="text-xs font-medium">
                {t('activity.sheet.diff')}
              </h3>
              <dl className="grid gap-1 rounded-lg bg-muted p-2 font-mono text-xs">
                {diff.map((d) => (
                  <div
                    key={d.field}
                    className="grid gap-x-3 sm:grid-cols-[8rem_1fr_1fr]"
                  >
                    <dt className="text-muted-foreground">{d.field}</dt>
                    <dd>
                      <span className="sr-only">{t('drift.before')}: </span>
                      <span className="text-tone-danger break-all">
                        {d.before}
                      </span>
                    </dd>
                    <dd>
                      <span className="sr-only">{t('drift.after')}: </span>
                      <span className="text-tone-success break-all">
                        {d.after}
                      </span>
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          {tab && onOpenTab ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onOpenTab(tab)
                onClose()
              }}
            >
              {t(`activity.open.${item.area as OpenArea}`)}
            </Button>
          ) : null}
          <Button type="button" onClick={onClose}>
            {t('activity.close')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

// ref: fad76fb0130f
