import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { databaseDetailQueryOptions } from '../../queries/databases'
import { usePITRStatus } from '../../queries/pitr'
import type { AppDetail } from '../../types/appDetail'
import { linkedDatabases } from '../overview/wiringModel'
import { FieldLabel } from '@/components/ui/typography'

type Props = { name: string; startedAt: string }

function PITRLink({ name, startedAt }: Props) {
  const { t } = useTranslation('deployDetail')
  const status = usePITRStatus(name)
  // Without a base backup or a restore mode the card offers no dialog.
  if (
    !status.data?.enabled ||
    !status.data.has_base_backup ||
    status.data.restore_modes?.length === 0
  )
    return null
  return (
    <Link
      to="/databases/$name/overview"
      params={{ name }}
      search={{ restore_at: startedAt }}
      hash="point-in-time"
      className="block text-sm underline underline-offset-4"
    >
      {t('drawer.restoreBefore', { name })}
    </Link>
  )
}

// Only Postgres restores in place to a chosen time, so other engines get no link.
function PostgresRestore(props: Props) {
  const database = useQuery(databaseDetailQueryOptions(props.name))
  return database.data?.engine === 'postgres' ? <PITRLink {...props} /> : null
}

/** RestoreBeforeDeploy links each linked database with point in time restore to the deploy start. */
export function RestoreBeforeDeploy({
  app,
  startedAt,
  status,
}: {
  app: AppDetail | undefined
  startedAt: string
  status?: string
}) {
  const { t } = useTranslation('deployDetail')
  const names = app ? linkedDatabases(app) : []
  // A refused deploy changed nothing, so there is nothing to restore from.
  if (names.length === 0 || !startedAt || status === 'refused') return null
  return (
    <section className="flex flex-col gap-1 empty:hidden [&:not(:has(a))]:hidden">
      <h3>
        <FieldLabel as="span">{t('drawer.restoreSection')}</FieldLabel>
      </h3>
      {names.map((name) => (
        <PostgresRestore key={name} name={name} startedAt={startedAt} />
      ))}
    </section>
  )
}

// ref: 5db25d85301c
