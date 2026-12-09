import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  LayersGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { helperKey, useAppHelpers } from '../../queries/appHelpers'
import type { AppHelper } from '../../types/appHelpers'

const BAD_STATES = new Set(['failed', 'exited', 'missing'])

function HelperRow({ app, helper }: { app: string; helper: AppHelper }) {
  const { t } = useTranslation('appContainers')
  const bad = BAD_STATES.has(helper.state)
  const Icon = bad ? TriangleAlertGlassIcon : CircleCheckGlassIcon
  const good = helper.state === 'running' || helper.state === 'succeeded'
  return (
    <li className="flex flex-wrap items-center gap-2 py-1.5 text-sm">
      {bad || good ? (
        <Icon className="size-4" aria-hidden="true" />
      ) : (
        <LayersGlassIcon className="size-4" aria-hidden="true" />
      )}
      <span className="font-medium">{helper.name}</span>
      <span className="text-muted-foreground">
        {t(`helpers.kind.${helper.kind}`)}
        {helper.replica > 0 ? ` #${helper.replica}` : ''}
      </span>
      <span className={bad ? 'text-destructive' : 'text-muted-foreground'}>
        {t(`helpers.state.${helper.state}`)}
        {helper.exit_code !== undefined
          ? `, ${t('helpers.exit', { code: helper.exit_code })}`
          : ''}
        {helper.oom_killed ? `, ${t('helpers.oom')}` : ''}
        {helper.restart_count
          ? `, ${t('helpers.restarts', { total: helper.restart_count })}`
          : ''}
      </span>
      <Link
        to="/apps/$name/logs"
        params={{ name: app }}
        search={{ tab: 'helpers', helper: helperKey(helper) }}
        className="ml-auto underline underline-offset-4"
      >
        {t('helpers.logs')}
      </Link>
    </li>
  )
}

export function AppHelpersCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appContainers')
  const { data: app } = useAppHelpers(appName)
  const helpers = app?.helpers ?? []
  if (helpers.length === 0) return null
  return (
    <section className="rounded-lg border bg-card px-4 py-3">
      <h2 className="text-sm font-semibold">{t('helpers.title')}</h2>
      {app?.helpers_note ? (
        <p className="text-sm text-muted-foreground">{t('helpers.note')}</p>
      ) : null}
      <ul className="divide-y">
        {helpers.map((h) => (
          <HelperRow key={helperKey(h)} app={appName} helper={h} />
        ))}
      </ul>
    </section>
  )
}

// ref: 3941fb130e83
