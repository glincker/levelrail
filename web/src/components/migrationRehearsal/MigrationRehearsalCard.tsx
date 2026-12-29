import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { ApiError } from '@/lib/apiError'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  useMigrationRehearsals,
  useRehearsalDrill,
  useStartBackupRehearsal,
  useStartRehearsal,
  type MigrationRehearsals,
} from '../../queries/migrationRehearsal'
import { RehearsalResult } from './RehearsalResult'

/** MigrationRehearsalCard runs an app's migration on a temporary copy of its database and keeps the results. */
export function MigrationRehearsalCard({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('migrationRehearsal')
  const { data, error } = useMigrationRehearsals(appName)

  // Not allowed, or not available on this server: there is nothing to act on here.
  if (error instanceof ApiError && [403, 404, 501].includes(error.status)) {
    return null
  }
  if (!data && !error) return null
  // An app without a database has nothing to rehearse.
  if (data?.databases.length === 0 && data.rehearsals.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <FlaskConicalGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error ? (
          <p role="alert" className="text-sm text-tone-danger">
            {error.message}
          </p>
        ) : null}
        {data ? (
          <>
            <RehearsalForm appName={appName} data={data} />
            <RehearsalHistory rehearsals={data.rehearsals} />
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

function RehearsalForm({
  appName,
  data,
}: Readonly<{ appName: string; data: MigrationRehearsals }>) {
  const { t } = useTranslation('migrationRehearsal')
  const start = useStartRehearsal(appName)
  const [image, setImage] = useState('')
  const [command, setCommand] = useState('')
  const [skip, setSkip] = useState('')
  const [picked, setPicked] = useState('')
  const database = picked || (data.databases[0] ?? '')
  const running = data.rehearsals.some((r) => !r.finished_at)
  const needsCommand = !data.command && command.trim() === ''
  const input = () => ({
    image: image.trim() || undefined,
    command: command.trim() || undefined,
    database: database || undefined,
    skip_env: skip.split(/[\s,]+/).filter(Boolean),
  })

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        start.mutate(input())
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="rehearsal-image">{t('image')}</FieldLabel>
          <Input
            id="rehearsal-image"
            value={image}
            placeholder={t('imagePlaceholder')}
            onChange={(e) => setImage(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="rehearsal-database">{t('database')}</FieldLabel>
          <NativeSelect
            id="rehearsal-database"
            value={database}
            onChange={(e) => setPicked(e.target.value)}
          >
            {data.databases.map((d) => (
              <option key={d} value={d}>
                {d}
              </option>
            ))}
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor="rehearsal-command">{t('command')}</FieldLabel>
          <Input
            id="rehearsal-command"
            value={command}
            placeholder={data.command ?? 'npm run migrate'}
            onChange={(e) => setCommand(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="rehearsal-skip">{t('skipEnv')}</FieldLabel>
          <Input
            id="rehearsal-skip"
            value={skip}
            placeholder="REPORTING_DATABASE_URL"
            onChange={(e) => setSkip(e.target.value)}
          />
          <FieldDescription className="text-xs">
            {t('skipEnvHint')}
          </FieldDescription>
        </Field>
      </div>
      {start.error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {start.error.message}
        </p>
      ) : null}
      <Button
        type="submit"
        size="sm"
        disabled={start.isPending || running || needsCommand || !database}
      >
        {running ? t('running') : t('start')}
      </Button>
      <div className="space-y-2 border-t pt-4">
        <p className="text-sm text-muted-foreground">{t('boot.description')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={start.isPending || running || !database}
          onClick={() =>
            start.mutate({ ...input(), source: 'backup', boot: true })
          }
        >
          {t('boot.start')}
        </Button>
      </div>
      <BackupRehearsal appName={appName} database={database} />
    </form>
  )
}

export function BackupRehearsal({
  appName,
  database,
  label,
}: Readonly<{ appName: string; database: string; label?: string }>) {
  const { t } = useTranslation('migrationRehearsal')
  const start = useStartBackupRehearsal(appName)
  const drill = useRehearsalDrill(start.data?.drill_id)
  const result = drill.data
  const running = !!start.data && (!result || result.status === 'running')
  // A drill that only checked the file did not restore it.
  const restored = result?.status === 'passed' && result.restore_ok
  const error = start.error ?? drill.error

  return (
    <div className="space-y-2 border-t pt-4">
      <p className="text-sm text-muted-foreground">{t('backup.description')}</p>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={start.isPending || (running && !drill.error) || !database}
        onClick={() => start.mutate(database)}
      >
        {label ?? t('backup.start')}
      </Button>
      {error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {error.message}
        </p>
      ) : null}
      {start.data && !error ? (
        <div role="status" className="text-sm">
          <p>
            {t('backup.taken', {
              database: start.data.database,
              when: formatRelativeTime(start.data.backup_started_at),
            })}
          </p>
          {running ? <p>{t('backup.restoring')}</p> : null}
          {!running && restored ? <p>{t('backup.restored')}</p> : null}
          {!running && !restored ? (
            <p className="text-tone-danger">
              {t('backup.notRestored')} {result?.error}
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

function RehearsalHistory({
  rehearsals,
}: Readonly<Pick<MigrationRehearsals, 'rehearsals'>>) {
  const { t } = useTranslation('migrationRehearsal')
  const [latest, ...older] = rehearsals
  if (!latest) return null
  return (
    <div className="space-y-3 border-t pt-4">
      <RehearsalResult run={latest} />
      {older.length > 0 ? (
        <section aria-label={t('history')}>
          <h3 className="mb-1 text-xs font-medium text-muted-foreground">
            {t('history')}
          </h3>
          <ul className="divide-y rounded-lg border">
            {older.map((r) => (
              <li key={r.id}>
                <details className="px-3 py-2 text-sm">
                  <summary className="cursor-pointer">
                    {t(`status.${r.status}`)}{' '}
                    <span className="text-muted-foreground">
                      {formatRelativeTime(r.created_at)}
                    </span>
                  </summary>
                  <div className="pt-3">
                    <RehearsalResult run={r} />
                  </div>
                </details>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}
