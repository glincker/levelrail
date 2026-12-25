import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { appDetailQueryOptions } from '../../../queries/apps'
import { useComparableDatabases } from '../../../queries/schemaCompare'
import type { AppDetail } from '../../../types/appDetail'
import { SchemaCompareButton } from './SchemaCompareButton'

function databasesOf(app: AppDetail | undefined): string[] {
  if (!app) return []
  return [
    app.database_attachment?.database_name,
    ...Object.values(app.database_env ?? {}).map((e) => e.database),
  ].filter((n) => n !== undefined)
}

/** PromoteSchemaLink offers a comparison when both apps of a promotion use their own PostgreSQL database. */
export function PromoteSchemaLink({
  sourceApp,
  targetApp,
}: Readonly<{ sourceApp: string; targetApp: string }>) {
  const { t } = useTranslation('schemaCompare')
  const source = useQuery(appDetailQueryOptions(sourceApp))
  const target = useQuery(appDetailQueryOptions(targetApp))
  const names = useComparableDatabases()
  const comparable = (app: AppDetail | undefined) =>
    databasesOf(app).find((n) => names.data?.includes(n))
  const from = comparable(source.data)
  const to = comparable(target.data)
  if (!from || !to || from === to) return null
  return <SchemaCompareButton database={to} other={from} label={t('promote')} />
}
