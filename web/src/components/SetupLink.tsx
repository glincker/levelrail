import { useTranslation } from 'react-i18next'

export type SetupRoute =
  | '/settings/backup-targets'
  | '/settings/storage'
  | '/databases/new'
  | '/nodes'
  | '/domains'
  | `/apps/${string}/domains`

export type SetupLabel =
  | 'addBackupTarget'
  | 'addStorage'
  | 'addServer'
  | 'createDatabase'
  | 'addDomain'
  | 'addEnvironment'

// Opens in a new tab so a half filled form or dialog is not lost.
export function SetupLink({
  to,
  labelKey,
}: Readonly<{ to: SetupRoute; labelKey: SetupLabel }>) {
  const { t } = useTranslation('setupLinks', { useSuspense: false })
  return (
    <a href={to} target="_blank" rel="noreferrer" className="underline">
      {t(labelKey)}
    </a>
  )
}
