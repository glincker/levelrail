import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { repoEnvHintOptions } from '../queries/repoEnvHints'
import { mergeEnvHintRows, type EnvHintRow } from '../lib/createAppFromGit'
import { CreateAppEnvFields } from './CreateAppEnvFields'

// Reads the repo's example env file once a repo and ref are picked and
// shows each required variable as an empty field next to the user's own.
// The parent blocks the deploy button while a required one stays empty.
export function GitRepoEnvFields({
  repoUrl,
  gitRef,
  baseDirectory,
  token,
  rows,
  onRowsChange,
  disabled,
}: {
  repoUrl: string
  gitRef: string
  baseDirectory: string
  token?: string
  rows: EnvHintRow[]
  onRowsChange: (rows: EnvHintRow[]) => void
  disabled: boolean
}) {
  const { t } = useTranslation('appSetup')
  const enabled = repoUrl !== '' && gitRef !== ''
  const query = useQuery(
    repoEnvHintOptions(
      {
        repo_url: repoUrl,
        ref: gitRef,
        base_directory: baseDirectory || undefined,
        token: token || undefined,
      },
      enabled,
    ),
  )
  const hints = query.data
  useEffect(() => {
    if (!hints) return
    const next = mergeEnvHintRows(rows, hints)
    if (next !== rows) onRowsChange(next)
    // rows is read only to keep typed values; re-running on its own change
    // would loop.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hints])

  return (
    <div className="space-y-2" data-testid="git-env-hints">
      {enabled && query.isPending ? (
        <p className="text-muted-foreground text-xs" role="status">
          {t('envHints.scanning')}
        </p>
      ) : null}
      <CreateAppEnvFields
        rows={rows}
        onRowsChange={onRowsChange}
        disabled={disabled}
        help={rows.some((r) => !r.custom) ? t('envHints.help') : undefined}
      />
    </div>
  )
}
