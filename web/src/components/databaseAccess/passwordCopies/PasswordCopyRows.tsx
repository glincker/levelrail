import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { PasswordCopy } from '../../../queries/databasePasswordRotation'
import { copyId } from './copyChoice'

/** One line per app variable that holds the password: linked first, or left with the reason. */
export function PasswordCopyRows({
  copies,
  unlinked,
  onToggle,
}: Readonly<{
  copies: PasswordCopy[]
  unlinked: ReadonlySet<string>
  onToggle: (id: string, link: boolean) => void
}>) {
  const { t } = useTranslation('passwordCopies')
  return (
    <ul className="divide-y text-sm">
      {copies.map((copy) => {
        const id = copyId(copy)
        const shared = copy.source !== 'env' && copy.source !== 'secret'
        return (
          <li key={id} className="flex items-start justify-between gap-3 py-2">
            <div className="min-w-0 flex-1">
              <TruncatedText text={copy.app} className="font-medium" />
              <TruncatedText
                text={copy.key || t('hiddenKey')}
                className="font-mono text-xs text-muted-foreground"
              />
              {shared ? (
                <p className="text-xs text-muted-foreground">
                  {t(`shared.${copy.source}`)}
                </p>
              ) : null}
              {copy.reason ? (
                <p className="text-xs text-muted-foreground">
                  {t(`reason.${copy.reason}`, {
                    defaultValue: t('reason.other'),
                  })}
                </p>
              ) : null}
            </div>
            {copy.reason ? (
              <span className="text-xs text-muted-foreground">{t('left')}</span>
            ) : (
              <label className="flex items-center gap-2 text-xs">
                <Checkbox
                  checked={!unlinked.has(id)}
                  onCheckedChange={(checked) => {
                    onToggle(id, checked)
                  }}
                  aria-label={t('linkOne', { app: copy.app, key: copy.key })}
                />
                {t('link')}
              </label>
            )}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 22ba48a906ca
