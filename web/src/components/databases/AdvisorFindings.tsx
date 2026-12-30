import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useDatabase } from '../../queries/databases'
import {
  advisorStatement,
  useDatabaseAdvisor,
  type AdvisorFinding,
} from '../../queries/databaseAdvisor'
import { ApiError } from '../../lib/apiError'
import { Badge } from '../ui/badge'
import { Button } from '../ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../ui/card'
import { CodeBlock } from '../ui/code-block'
import { Skeleton } from '../ui/skeleton'
import { MaintenanceActions } from './MaintenanceActions'
import { IndexFixButton, IndexFixHistory } from './IndexFixButton'

const SEVERITY_VARIANT = {
  info: 'info',
  warn: 'warning',
  critical: 'destructive',
} as const

const SUPPORTED_ENGINES = new Set(['postgres', 'mysql', 'mariadb', 'mongodb'])

function evidenceText(value: unknown): string {
  return typeof value === 'string' ? value : JSON.stringify(value)
}

function Finding({
  finding,
  databaseName,
  postgres,
}: {
  finding: AdvisorFinding
  databaseName: string
  postgres: boolean
}) {
  const { t } = useTranslation('dbAdvisor')
  const sql = postgres ? advisorStatement(finding) : ''
  return (
    <li className="space-y-2 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <Badge variant={SEVERITY_VARIANT[finding.severity]}>
          {t(`severity.${finding.severity}`)}
        </Badge>
        <span className="font-medium">{finding.title}</span>
        {finding.object ? (
          <span className="font-mono break-all text-muted-foreground">
            {finding.object}
          </span>
        ) : null}
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-xs">
        {Object.entries(finding.evidence ?? {}).map(([key, value]) => (
          <div key={key} className="contents">
            <dt className="text-muted-foreground">{key}</dt>
            <dd className="font-mono break-all">{evidenceText(value)}</dd>
          </div>
        ))}
      </dl>
      {finding.suggestion ? (
        <p className="text-sm text-muted-foreground">{finding.suggestion}</p>
      ) : null}
      {postgres ? (
        <IndexFixButton database={databaseName} finding={finding} />
      ) : null}
      {postgres && finding.kind === 'dead_tuples' && finding.object ? (
        <MaintenanceActions database={databaseName} object={finding.object} />
      ) : null}
      {postgres && finding.kind === 'connections_near_limit' ? (
        <Button
          size="sm"
          variant="outline"
          nativeButton={false}
          render={
            <Link
              to="/databases/$name/overview"
              params={{ name: databaseName }}
            />
          }
        >
          {t('setUpPooling')}
        </Button>
      ) : null}
      {sql ? (
        <CodeBlock
          code={sql}
          language="sql"
          wrap
          actions={
            <Button
              size="xs"
              variant="ghost"
              nativeButton={false}
              render={
                <Link
                  to="/databases/$name/console"
                  params={{ name: databaseName }}
                  search={{ sql }}
                />
              }
            >
              {t('openConsole')}
            </Button>
          }
        />
      ) : null}
    </li>
  )
}

/** AdvisorFindings lists what the database advisor found. It never runs SQL itself. */
export function AdvisorFindings({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('dbAdvisor')
  const { data: database } = useDatabase(databaseName)
  const engine = database?.engine ?? ''
  const postgres = engine === 'postgres'
  // MongoDB is only advised when managed.
  const supported =
    SUPPORTED_ENGINES.has(engine) &&
    !(engine === 'mongodb' && database?.external)
  const { data, isLoading, error } = useDatabaseAdvisor(databaseName, supported)
  if (!supported) return null
  const findings = data?.findings ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {isLoading ? <Skeleton className="h-16 w-full" /> : null}
        {error ? (
          <p className="text-sm text-muted-foreground" role="alert">
            {error instanceof ApiError && error.status === 403
              ? t('noAccess')
              : t('error', { message: error.message })}
          </p>
        ) : null}
        {data && findings.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        {findings.length > 0 ? (
          <ul className="divide-y divide-border">
            {findings.map((f) => (
              <Finding
                key={f.id}
                finding={f}
                databaseName={databaseName}
                postgres={postgres}
              />
            ))}
          </ul>
        ) : null}
        {data?.truncated ? (
          <p className="text-sm text-muted-foreground">{t('truncated')}</p>
        ) : null}
        {postgres ? <IndexFixHistory database={databaseName} /> : null}
      </CardContent>
    </Card>
  )
}

// ref: 35a2c9b88395
