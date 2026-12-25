import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { InfoGlassIcon, ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useDatabase } from '../../queries/databases'
import type { DatabaseUpgrades } from '../../types/databaseUpgrades'
import { supportVariant } from './upgradeHelpers'

const BackupSetupDialog = lazy(() =>
  import('../databases/backupSetup/BackupSetupDialog').then((m) => ({
    default: m.BackupSetupDialog,
  })),
)

// The API words these blockers; matching their prefix turns them into a call to action.
const NO_TARGET_PREFIX = 'no saved backup target'
const SERVER_OFFLINE_PREFIX = 'server not connected'

/** CurrentVersionCard states what the database runs, how long it is supported and what blocks an upgrade. */
export function CurrentVersionCard({
  data,
  databaseName,
}: {
  data: DatabaseUpgrades
  databaseName: string
}) {
  const { t } = useTranslation('databaseUpgrades')
  const { data: database } = useDatabase(databaseName)
  const [setupOpen, setSetupOpen] = useState(false)
  const needsTarget = data.blockers.some((b) => b.startsWith(NO_TARGET_PREFIX))
  const serverOffline = data.blockers.some((b) =>
    b.startsWith(SERVER_OFFLINE_PREFIX),
  )
  const otherBlockers = data.blockers.filter(
    (b) =>
      !b.startsWith(NO_TARGET_PREFIX) && !b.startsWith(SERVER_OFFLINE_PREFIX),
  )
  const { advice } = data
  const supportLabel =
    advice.support === 'eol_soon'
      ? advice.eol
        ? t('support.eol_soon', { date: advice.eol })
        : t('support.eol_soonNoDate')
      : t(`support.${advice.support}`)
  const advisories = advice.advisories ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('current.title')}</CardTitle>
        <CardDescription>
          {t('current.catalogUpdated', { date: advice.catalog_updated })}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-medium capitalize">{advice.engine}</span>
          <span className="font-mono">{advice.current}</span>
          <Badge variant={supportVariant(advice.support)}>{supportLabel}</Badge>
          {advice.line ? (
            <span className="text-muted-foreground">
              {t('current.line', { line: advice.line })}
            </span>
          ) : null}
        </div>

        {advice.floating ? (
          <p className="text-sm text-muted-foreground">
            {t('current.floating')}
          </p>
        ) : null}
        {!advice.comparable ? (
          <p className="text-sm text-muted-foreground">
            {t('current.notComparable')}
          </p>
        ) : null}

        {advisories.length > 0 ? (
          <div className="space-y-1.5">
            <p className="flex items-center gap-1.5 text-sm font-medium">
              <ShieldAlertGlassIcon
                className="size-5 text-tone-warning"
                aria-hidden="true"
              />
              {t('current.advisories')}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {advisories.map((id) => (
                <Badge key={id} variant="destructive" className="font-mono">
                  {id}
                </Badge>
              ))}
            </div>
          </div>
        ) : null}

        {advice.manual_reason ? (
          <Alert>
            <InfoGlassIcon
              className="text-tone-info"
              size="1.4em"
              aria-hidden="true"
            />
            <AlertTitle>{t('current.manualReason')}</AlertTitle>
            <AlertDescription>{advice.manual_reason}</AlertDescription>
          </Alert>
        ) : null}
        {advice.notes || advice.note ? (
          <p className="text-sm text-muted-foreground">
            {[advice.notes, advice.note].filter(Boolean).join(' ')}
          </p>
        ) : null}

        {serverOffline ? (
          <Alert>
            <AlertTitle>{t('current.serverOfflineTitle')}</AlertTitle>
            <AlertDescription className="space-y-2">
              <p>{t('current.serverOfflineBody')}</p>
              {database?.node_id ? (
                <Link
                  to="/nodes/$id"
                  params={{ id: database.node_id }}
                  className={buttonVariants({ size: 'sm' })}
                >
                  {t('current.serverOfflineButton')}
                </Link>
              ) : null}
            </AlertDescription>
          </Alert>
        ) : null}
        {needsTarget ? (
          <Alert>
            <AlertTitle>{t('current.backupCtaTitle')}</AlertTitle>
            <AlertDescription>
              <Button size="sm" onClick={() => setSetupOpen(true)}>
                {t('current.backupCtaButton')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        {setupOpen ? (
          <Suspense fallback={null}>
            <BackupSetupDialog
              database={database}
              open={setupOpen}
              onOpenChange={setSetupOpen}
            />
          </Suspense>
        ) : null}
        {otherBlockers.length > 0 ? (
          <Alert variant="destructive">
            <AlertTitle>{t('current.blockersTitle')}</AlertTitle>
            <AlertDescription>
              <ul className="list-disc space-y-0.5 pl-4">
                {otherBlockers.map((b) => (
                  <li key={b}>{b}</li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
        ) : null}
      </CardContent>
    </Card>
  )
}
