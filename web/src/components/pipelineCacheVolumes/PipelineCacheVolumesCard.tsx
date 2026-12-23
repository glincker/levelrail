import { useTranslation } from 'react-i18next'
import { BroomGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useAbilities } from '@/hooks/useAbilities'
import { formatAge, formatSize } from '@/lib/format'
import {
  usePipelineCacheVolumes,
  usePruneCacheVolumes,
} from './usePipelineCacheVolumes'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Job cache volumes keep builds fast; pruning evicts old unused ones down to the server's cap.
export function PipelineCacheVolumesCard() {
  const { t } = useTranslation('pipelineCacheVolumes')
  const { can } = useAbilities()
  const list = usePipelineCacheVolumes()
  const prune = usePruneCacheVolumes()
  const volumes = list.data?.volumes ?? []

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle>{t('title')}</CardTitle>
            <CardDescription>
              {list.data
                ? t('total', {
                    count: volumes.length,
                    size: formatSize(list.data.total_bytes),
                  })
                : t('description')}
            </CardDescription>
          </div>
          <ConfirmAction
            title={t('pruneTitle')}
            consequences={[t('pruneConsequence')]}
            confirmLabel={t('prune')}
            pending={prune.isPending}
            error={prune.isError ? prune.error.message : null}
            onOpenChange={(isOpen) => {
              if (isOpen) prune.reset()
            }}
            onConfirm={(close) => {
              prune.mutate(undefined, { onSuccess: close })
            }}
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!can('root') || volumes.length === 0}
                title={can('root') ? undefined : t('rootOnly')}
                onClick={open}
              >
                <BroomGlassIcon className="size-5" aria-hidden="true" />
                {t('prune')}
              </Button>
            )}
          />
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        {list.isPending ? (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        ) : list.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {list.error.message}
          </p>
        ) : volumes.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ul className="divide-y rounded-md border">
            {volumes.map((v) => (
              <li
                key={v.name}
                className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 text-sm"
              >
                <span className="min-w-0 flex-1 truncate font-mono text-xs">
                  <ClipReveal text={v.name} />
                  {v.name}
                </span>
                <span className="text-xs text-muted-foreground">
                  {formatSize(v.size_bytes)}
                </span>
                <span className="text-xs text-muted-foreground">
                  {formatAge(v.created_at)}
                </span>
                {v.in_use ? (
                  <span className="text-xs text-tone-success">
                    {t('inUse')}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        {prune.isSuccess ? (
          <p role="status" className="text-sm text-tone-success">
            {t('pruned', {
              count: prune.data.removed.length,
              size: formatSize(prune.data.freed_bytes),
            })}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 04c6f263b185
