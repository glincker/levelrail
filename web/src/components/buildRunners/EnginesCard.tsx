import { useTranslation } from 'react-i18next'
import { ServerGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type {
  BuildRunner,
  BuildRunnersView,
  DriverCapabilities,
} from '../../queries/buildRunners'
import { TruncatedText } from '@/components/ui/TruncatedText'

const FLAGS = [
  ['stage_events', 'stageEvents'],
  ['per_stage_cache', 'perStageCache'],
  ['rootless', 'rootless'],
] as const satisfies readonly (readonly [keyof DriverCapabilities, string])[]

function CapabilityChips({ caps }: Readonly<{ caps: DriverCapabilities }>) {
  const { t } = useTranslation('deploys')
  const platforms = caps.platforms ?? []
  return (
    <>
      {FLAGS.filter(([key]) => caps[key]).map(([key, label]) => (
        <Badge key={key} variant="outline">
          {t(`runners.engines.cap.${label}`)}
        </Badge>
      ))}
      {platforms.map((p) => (
        <Badge key={p} variant="muted">
          {p}
        </Badge>
      ))}
    </>
  )
}

function EngineRow({ runner }: Readonly<{ runner: BuildRunner }>) {
  const { t } = useTranslation('deploys')
  const drivers = runner.driver_capabilities ?? []
  const skip = [runner.skip_reason, runner.driver_skip].filter(Boolean)
  return (
    <li
      data-testid="engine-row"
      className="flex flex-col gap-1 border-b border-border px-2 py-1.5 last:border-b-0"
    >
      <span className="flex flex-wrap items-center gap-2">
        <ServerGlassIcon
          className="size-4 text-muted-foreground"
          aria-hidden="true"
        />
        <TruncatedText
          as="span"
          text={runner.name}
          className="truncate text-sm font-medium"
        />
        {runner.elastic ? (
          <Badge variant="muted">{t('runners.engines.elastic')}</Badge>
        ) : null}
        {runner.picked ? (
          <Badge variant="accent">{t('runners.engines.picked')}</Badge>
        ) : null}
      </span>
      {drivers.map((d) => (
        <span
          key={d.name}
          className="flex flex-wrap items-center gap-1.5 pl-6 text-xs"
        >
          <span className="font-medium text-foreground">{d.name}</span>
          <CapabilityChips caps={d.capabilities} />
        </span>
      ))}
      {skip.map((why) => (
        <span
          key={why}
          className="flex items-center gap-1.5 pl-6 text-xs text-muted-foreground"
        >
          <TriangleAlertGlassIcon className="size-4" aria-hidden="true" />
          {t('runners.engines.skipped', { reason: why })}
        </span>
      ))}
    </li>
  )
}

// Which build engine each runner offers and what it can do, so a missing engine is visible before a build falls back.
export function EnginesCard({ view }: Readonly<{ view: BuildRunnersView }>) {
  const { t } = useTranslation('deploys')
  const runners = view.runners ?? []
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-sm">
          {t('runners.engines.title')}
          {view.driver ? (
            <Badge variant="outline">
              {t('runners.engines.selected', { driver: view.driver })}
            </Badge>
          ) : null}
        </CardTitle>
        {view.pick_reason ? (
          <p className="text-xs text-muted-foreground">
            {t('runners.engines.next', { reason: view.pick_reason })}
          </p>
        ) : null}
      </CardHeader>
      <CardContent>
        <ul>
          {runners.map((r) => (
            <EngineRow key={r.id || r.name} runner={r} />
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}
