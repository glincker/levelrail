import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { appDriftQueryOptions, type AppDrift } from '../../queries/appDrift'

/** Drift against the last deploy baseline; fetched only after the user asks, so first load stays unchanged. */
export function AppDriftBadge({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('deploys')
  const [asked, setAsked] = useState(false)
  const { data, isFetching, isError } = useQuery(
    appDriftQueryOptions(appName, asked),
  )

  return (
    <div className="flex flex-wrap items-center gap-2">
      {data?.drifted ? (
        <Badge variant="warning">
          {t('drift.badge', {
            count: data.changes.length + data.env_changes.length,
          })}
        </Badge>
      ) : data ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('drift.none')}
        </span>
      ) : null}
      {isError ? (
        <span className="text-xs text-destructive">{t('drift.failed')}</span>
      ) : null}
      <Button
        size="sm"
        variant="outline"
        disabled={isFetching}
        onClick={() => {
          setAsked(true)
        }}
      >
        {t('drift.check')}
      </Button>
      {data?.drifted ? <DriftDetails appName={appName} drift={data} /> : null}
    </div>
  )
}

function DriftDetails({
  appName,
  drift,
}: Readonly<{ appName: string; drift: AppDrift }>) {
  const { t } = useTranslation('appDrift')
  const canDeploy = useCanDeploy()

  return (
    <div className="flex basis-full flex-col gap-2 text-xs">
      {drift.changes.length > 0 ? (
        <div className="overflow-x-auto">
          <table className="w-full table-fixed text-left">
            <thead className="text-muted-foreground">
              <tr>
                <th className="font-medium">{t('field')}</th>
                <th className="font-medium">{t('deployed')}</th>
                <th className="font-medium">{t('saved')}</th>
              </tr>
            </thead>
            <tbody>
              {drift.changes.map((c) => (
                <tr key={c.field} className="align-top">
                  <td className="break-all font-mono">{c.field}</td>
                  <td className="break-all">{c.from || t('empty')}</td>
                  <td className="break-all">{c.to || t('empty')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
      {drift.env_changes.length > 0 ? (
        <ul className="flex flex-col gap-1">
          {drift.env_changes.map((e) => (
            <li key={e.key} className="break-all">
              <span className="font-mono">{e.key}</span>{' '}
              <span className="text-muted-foreground">
                {t(`env.${e.status}`, { defaultValue: e.status })}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {canDeploy ? (
        <div>
          <Button
            size="sm"
            nativeButton={false}
            render={
              <Link to="/apps/$name/deploys" params={{ name: appName }} />
            }
          >
            {t('deploy')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}
