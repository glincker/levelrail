import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import {
  useKeepAfterRestore,
  type AfterRestoreItem,
} from '../../queries/afterRestore'
import { RemovePanel } from './RemovePanel'
import { TakeBackPanel } from './TakeBackPanel'

const RECOVERY_DOC =
  'https://docs.levelrail.com/disaster-recovery#after-a-restore-containers-the-backup-does-not-know'

export function AfterRestoreRow({ item }: { item: AfterRestoreItem }) {
  const { t } = useTranslation('afterRestore')
  const id = useId()
  const keep = useKeepAfterRestore()
  const [panel, setPanel] = useState<'remove' | 'takeBack' | null>(null)
  const canTakeBack =
    item.main && Boolean(item.app) && item.reason === 'service_deleted'

  return (
    <li className="space-y-2 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span id={id} className="min-w-0 font-medium">
          <TruncatedText text={item.name} />
        </span>
        <Badge variant={item.running ? 'success' : 'muted'}>
          {t(item.running ? 'running' : 'stopped')}
        </Badge>
        {item.kept ? <Badge variant="outline">{t('kept')}</Badge> : null}
        <div className="ml-auto flex flex-wrap gap-1">
          {item.kept ? null : (
            <Button
              type="button"
              size="sm"
              variant="outline"
              aria-describedby={id}
              disabled={keep.isPending}
              onClick={() => keep.mutate([item])}
            >
              {t('keep')}
            </Button>
          )}
          {canTakeBack ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              aria-describedby={id}
              aria-expanded={panel === 'takeBack'}
              onClick={() => setPanel(panel === 'takeBack' ? null : 'takeBack')}
            >
              {t('takeBack')}
            </Button>
          ) : null}
          {item.only_copy ? null : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-describedby={id}
              aria-expanded={panel === 'remove'}
              onClick={() => setPanel(panel === 'remove' ? null : 'remove')}
            >
              {t('remove')}
            </Button>
          )}
        </div>
      </div>
      <div className="space-y-0.5 text-xs text-muted-foreground">
        <TruncatedText text={item.image} className="font-mono" />
        <p>
          {item.server_id || t('thisServer')}
          {' · '}
          {item.created_at
            ? t('created', { time: formatDateTime(item.created_at) })
            : t('createdUnknown')}
        </p>
        {!item.details_known ? (
          <p>{t('detailsUnknown')}</p>
        ) : item.volumes.length === 0 ? (
          <p>{t('noVolumes')}</p>
        ) : (
          <p className="break-all">
            {t('volumes')}
            {': '}
            {item.volumes.map((v) => `${v.source}:${v.target}`).join(', ')}
          </p>
        )}
        {item.only_copy ? <p>{t('onlyCopy')}</p> : null}
        {item.database ? (
          <p>
            {t('databaseHint')}{' '}
            <a
              href={RECOVERY_DOC}
              target="_blank"
              rel="noreferrer"
              className="underline"
            >
              {t('docs')}
            </a>
          </p>
        ) : null}
      </div>
      {keep.error ? (
        <p role="alert" className="text-xs text-destructive">
          {keep.error.message}
        </p>
      ) : null}
      {panel === 'remove' ? (
        <RemovePanel item={item} onCancel={() => setPanel(null)} />
      ) : null}
      {panel === 'takeBack' ? <TakeBackPanel item={item} /> : null}
    </li>
  )
}

// ref: 19960ef8b2d4
