import { useTranslation } from 'react-i18next'
import { useDatabase } from '../../queries/databases'
import { BetaBadge } from '../BetaBadge'
import { ExplorerStatusStrip } from './ExplorerStatusStrip'
import { SqlConsole } from './SqlConsole'
import {
  READ_ONLY_ENGINES,
  SCHEDULED_WRITE_ENGINES,
  SQL_ENGINES,
} from './engines'
import { UnsupportedEngine } from './UnsupportedEngine'

export function DatabaseConsolePanel({
  databaseName,
  initialSql,
}: {
  databaseName: string
  initialSql?: string
}) {
  const { t } = useTranslation('databases')
  const { data: database } = useDatabase(databaseName)

  return (
    <div className="space-y-4">
      <h1 className="flex items-center gap-2 text-(length:--glinr-type-size-page) leading-(--glinr-type-leading-page) font-(weight:--glinr-type-heading-weight)">
        {t('viewer.console.title')}
        <BetaBadge />
      </h1>
      <ExplorerStatusStrip
        databaseName={databaseName}
        writable={!READ_ONLY_ENGINES.has(database.engine)}
      />
      {SQL_ENGINES.has(database.engine) ? (
        <SqlConsole
          databaseName={databaseName}
          initialSql={initialSql}
          readOnly={READ_ONLY_ENGINES.has(database.engine)}
          canScheduleWrites={SCHEDULED_WRITE_ENGINES.has(database.engine)}
        />
      ) : (
        <UnsupportedEngine engine={database.engine} />
      )}
    </div>
  )
}
