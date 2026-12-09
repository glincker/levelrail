import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { useLintMigration } from '../queries/migrationLint'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import { MigrationFindingList } from './MigrationFindingList'

const MODE_KEY = 'databases.migration_lint_mode'
const MODES = ['off', 'warn', 'block'] as const
const DIALECTS = [
  ['postgres', 'PostgreSQL'],
  ['mysql', 'MySQL'],
] as const

export function MigrationSafetyPanel() {
  const { t } = useTranslation('migrationSafety')
  const settings = useRuntimeSettings([MODE_KEY])
  const lint = useLintMigration()
  const [sql, setSql] = useState('')
  const [dialect, setDialect] = useState('postgres')
  const stored = settings.data?.settings.find((s) => s.key === MODE_KEY)?.value
  const mode = MODES.find((m) => m === (lint.data?.mode ?? stored))
  const findings = lint.data?.findings ?? []

  return (
    <section className="mt-6 space-y-3 border-t border-border pt-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold">{t('title')}</h3>
        {mode ? (
          <Badge
            variant={
              mode === 'block'
                ? 'success'
                : mode === 'warn'
                  ? 'warning'
                  : 'outline'
            }
          >
            {t('mode', { mode: t(`modes.${mode}`) })}
          </Badge>
        ) : null}
        <Link
          to="/settings/security-runtime"
          search={{ q: MODE_KEY }}
          className="text-sm underline underline-offset-4"
        >
          {t('change')}
        </Link>
      </div>
      {mode ? (
        <p className="text-xs text-muted-foreground">{t(`modeHelp.${mode}`)}</p>
      ) : null}
      <div className="space-y-1.5">
        <Label htmlFor="migration-sql">{t('sql')}</Label>
        <Textarea
          id="migration-sql"
          rows={3}
          className="font-mono"
          value={sql}
          placeholder="ALTER TABLE users DROP COLUMN name;"
          spellCheck={false}
          onChange={(e) => {
            setSql(e.target.value)
            lint.reset()
          }}
        />
        <p className="text-xs text-muted-foreground">{t('sqlHint')}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Label htmlFor="migration-dialect">{t('dialect')}</Label>
        <NativeSelect
          id="migration-dialect"
          value={dialect}
          onChange={(e) => {
            setDialect(e.target.value)
            lint.reset()
          }}
        >
          {DIALECTS.map(([value, name]) => (
            <option key={value} value={value}>
              {name}
            </option>
          ))}
        </NativeSelect>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={sql.trim() === '' || lint.isPending}
          onClick={() => {
            lint.mutate({ sql, dialect })
          }}
        >
          {t(lint.isPending ? 'checking' : 'check')}
        </Button>
      </div>
      <div aria-live="polite" className="space-y-2">
        {lint.isError ? (
          <p className="text-sm text-destructive">{lint.error.message}</p>
        ) : null}
        {lint.data && findings.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('clean')}</p>
        ) : null}
        {findings.length > 0 ? (
          <MigrationFindingList findings={findings} />
        ) : null}
        {lint.data?.truncated ? (
          <p className="text-xs text-muted-foreground">{t('truncated')}</p>
        ) : null}
      </div>
    </section>
  )
}

// ref: e5a33e9d76a1
