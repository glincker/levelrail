import { useState } from 'react'
import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { useDatabases } from '../../queries/databases'
import {
  useSqliteFiles,
  useSqliteMove,
  useSqliteMoveAction,
  useSqlitePlan,
} from '../../queries/sqliteMove'
import { volumeFilesQueryOptions } from '../../queries/volumeFiles'

function Picker({
  id,
  label,
  value,
  options,
  onChange,
}: {
  id: string
  label: string
  value: string
  options: string[]
  onChange: (v: string) => void
}) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Select<string>
        value={value}
        onValueChange={(v: string | null) => {
          onChange(v ?? '')
        }}
      >
        <SelectTrigger id={id} className="w-full">
          <SelectValue placeholder={label} />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o} value={o}>
              {o}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  )
}

function MoveBody({ app, volumes }: { app: string; volumes: string[] }) {
  const { t } = useTranslation('sqliteMove')
  const move = useSqliteMove(app, true)
  const [volume, setVolume] = useState('')
  const [path, setPath] = useState('')
  const [database, setDatabase] = useState('')
  const [envVar, setEnvVar] = useState('DATABASE_URL')
  const [confirm, setConfirm] = useState('')
  const [stopApp, setStopApp] = useState(false)
  const files = useSqliteFiles(app, volume)
  const databases = (useDatabases().data ?? [])
    .filter((d) => d.engine === 'postgres' && !d.external)
    .map((d) => d.name)
  const plan = useSqlitePlan(app)
  const action = useSqliteMoveAction(app)
  const phase = move.data?.phase ?? 'none'
  const running = phase === 'rehearsing' || phase === 'switching'
  const onError = (e: Error) => {
    toast.add({ title: e.message, type: 'error' })
  }
  const ready = volume !== '' && path !== ''

  return (
    <div className="space-y-4">
      {phase !== 'none' ? (
        <p className="rounded-md border border-border px-3 py-2 text-sm break-words">
          <span className="font-medium">
            {t(`phase.${phase}`, { defaultValue: phase })}
          </span>
          {move.data?.detail ? `: ${move.data.detail}` : ''}
        </p>
      ) : null}
      {phase === 'switched' ? null : (
        <>
          <div className="grid gap-3 sm:grid-cols-3">
            <Picker
              id="sqlite-volume"
              label={t('volume')}
              value={volume}
              options={volumes}
              onChange={(v) => {
                setVolume(v)
                setPath('')
                plan.reset()
              }}
            />
            <Picker
              id="sqlite-file"
              label={t('file')}
              value={path}
              options={files.data?.files ?? []}
              onChange={(v) => {
                setPath(v)
                plan.reset()
              }}
            />
            <Picker
              id="sqlite-database"
              label={t('database')}
              value={database}
              options={databases}
              onChange={setDatabase}
            />
          </div>
          {volume !== '' && files.data?.files.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('noFiles')}</p>
          ) : null}
        </>
      )}
      {plan.data ? (
        <div className="max-h-56 space-y-1 overflow-y-auto rounded-md border border-border px-3 py-2 text-sm">
          {plan.data.tables.map((tb) => (
            <p key={tb.name} className="break-words">
              <span className="font-mono">{tb.name}</span>{' '}
              <span className="text-muted-foreground">
                {t('rows', { total: tb.rows })}:{' '}
                {tb.columns
                  .map((c) => `${c.name} ${c.postgres_type}`)
                  .join(', ')}
              </span>
            </p>
          ))}
          {(plan.data.warnings ?? []).map((w) => (
            <p key={w} className="text-warning break-words">
              {w}
            </p>
          ))}
          {plan.data.leftover_sql ? (
            <a
              className="underline underline-offset-2"
              download="not-moved.sql"
              href={`data:application/sql;charset=utf-8,${encodeURIComponent(plan.data.leftover_sql)}`}
            >
              {t('leftoverSql')}
            </a>
          ) : null}
        </div>
      ) : null}
      {phase === 'rehearsed' ? (
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">{t('writesWarning')}</p>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={stopApp}
              onCheckedChange={(on) => {
                setStopApp(on === true)
              }}
            />
            {t('stopApp')}
          </label>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="sqlite-env">{t('envVar')}</FieldLabel>
              <Input
                id="sqlite-env"
                value={envVar}
                onChange={(e) => {
                  setEnvVar(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="sqlite-confirm">
                {t('confirm', { name: app })}
              </FieldLabel>
              <Input
                id="sqlite-confirm"
                value={confirm}
                autoComplete="off"
                onChange={(e) => {
                  setConfirm(e.target.value)
                }}
              />
            </Field>
          </div>
        </div>
      ) : null}
      {phase === 'switched' ? (
        <Field>
          <FieldLabel htmlFor="sqlite-undo">
            {t('confirm', { name: app })}
          </FieldLabel>
          <Input
            id="sqlite-undo"
            value={confirm}
            autoComplete="off"
            onChange={(e) => {
              setConfirm(e.target.value)
            }}
          />
        </Field>
      ) : null}
      <ModalFooter>
        {phase === 'switched' ? (
          <Button
            variant="outline"
            disabled={confirm !== app || action.isPending}
            onClick={() => {
              action.mutate({ action: 'undo', req: { confirm } }, { onError })
            }}
          >
            {t('undo')}
          </Button>
        ) : (
          <>
            <Button
              variant="outline"
              disabled={!ready || plan.isPending}
              onClick={() => {
                plan.mutate({ volume, path }, { onError })
              }}
            >
              {t('plan')}
            </Button>
            <Button
              variant="outline"
              disabled={
                !ready || database === '' || running || action.isPending
              }
              onClick={() => {
                action.mutate(
                  { action: 'rehearse', req: { volume, path, database } },
                  { onError },
                )
              }}
            >
              {t('rehearse')}
            </Button>
            <Button
              disabled={
                phase !== 'rehearsed' || confirm !== app || action.isPending
              }
              onClick={() => {
                action.mutate(
                  {
                    action: 'switch',
                    req: { env_var: envVar, confirm, stop_app: stopApp },
                  },
                  { onError },
                )
              }}
            >
              {t('switch')}
            </Button>
          </>
        )}
      </ModalFooter>
    </div>
  )
}

const SQLITE_FILE = /\.(db|sqlite|sqlite3)$/i

// A volume that cannot be listed, or is listed only in part, may still hold one.
function useMayHoldSqlite(app: string, volumes: string[], enabled: boolean) {
  return useQueries({
    queries: volumes.map((volume) => ({
      ...volumeFilesQueryOptions(app, volume, ''),
      retry: false,
      enabled,
    })),
    combine: (results) =>
      results.some(
        (r) =>
          r.isError ||
          r.data?.truncated === true ||
          (Array.isArray(r.data?.entries) &&
            r.data.entries.some(
              (e) => e.type !== 'dir' && SQLITE_FILE.test(e.name),
            )),
      ),
  })
}

/** SqliteMoveCard offers to move an app's SQLite file into a managed Postgres. */
export function SqliteMoveCard({
  app,
  volumes,
}: {
  app: string
  volumes: string[]
}) {
  const { t } = useTranslation('sqliteMove')
  const { can } = useAbilities()
  const [open, setOpen] = useState(false)
  const allowed = can('root')
  const found = useMayHoldSqlite(app, volumes, allowed)
  // An open dialog stays mounted while the listing refetches.
  if (!allowed || (!found && !open)) return null
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-md border border-border px-4 py-3">
      <BrandIcon name="postgres" className="size-6" aria-hidden="true" />
      <p className="min-w-0 flex-1 text-sm">{t('intro')}</p>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={t('title')}
        subtitle={t('description')}
      >
        {open ? <MoveBody app={app} volumes={volumes} /> : null}
      </ModalShell>
    </div>
  )
}

// ref: 044cdf116fd9
