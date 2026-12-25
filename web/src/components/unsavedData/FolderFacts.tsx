import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatRelativeTime } from '../../lib/relativeTime'
import type { UnsavedFolder } from '../../queries/unsavedData'
import { sizeText } from './unsavedText'

/** Path, kind, size and last write of one folder. */
export function FolderFacts({ folder }: { folder: UnsavedFolder }) {
  const { t } = useTranslation('unsavedData')
  const facts = [
    t(`reason.${folder.reason}`, { defaultValue: '' }),
    t('size.files', { count: folder.files }),
    sizeText(t, folder.bytes, folder.at_least),
    folder.last_write
      ? t('size.lastWrite', { when: formatRelativeTime(folder.last_write) })
      : '',
  ].filter(Boolean)
  return (
    <div className="min-w-0 flex-1">
      <TruncatedText text={folder.path} className="font-mono text-sm" />
      <p className="text-xs text-muted-foreground">{facts.join(' · ')}</p>
      {folder.blocked ? (
        <p className="text-xs text-tone-warning">
          {t(`blocked.${folder.blocked}`, {
            defaultValue: t('blocked.other'),
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: aa38c25368d0
