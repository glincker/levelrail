import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { Switch } from '@/components/ui/switch'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useSetStandingFix,
  useStandingFixes,
  type StandingFix,
} from '../../queries/fixit'

function standingState(s: StandingFix) {
  if (!s.enabled) return 'off'
  if (s.status === 'stopped' || s.status === 'refused') return s.status
  return s.status === 'applied' ? 'applied' : 'on'
}

const LED = {
  on: 'ok',
  applied: 'ok',
  refused: 'warn',
  stopped: 'fault',
} as const

function StandingSwitch({ fix, name }: { fix: StandingFix; name?: string }) {
  const { t } = useTranslation('fixit')
  const isRoot = useIsRoot()
  const set = useSetStandingFix()
  const id = useId()
  const state = standingState(fix)
  return (
    <div className="flex items-center gap-2" title={fix.message}>
      {state === 'off' ? null : <TelemetryLed state={LED[state]} />}
      <label htmlFor={id} className="text-xs text-muted-foreground">
        {name ? <span className="text-foreground">{name} </span> : null}
        {t(`standing.${state}`)}
      </label>
      <Switch
        id={id}
        size="sm"
        checked={fix.enabled}
        disabled={!isRoot || set.isPending}
        aria-label={t('standing.label', { title: fix.title })}
        onCheckedChange={(enabled: boolean) => {
          set.mutate({ fixId: fix.fix_id, enabled })
        }}
      />
      {set.isError ? (
        <span role="alert" className="text-xs text-destructive">
          {set.error.message}
        </span>
      ) : null}
    </div>
  )
}

/** StandingToggle lets a safe fix apply without a click; fixes that need a choice render nothing. */
export function StandingToggle({ fixId }: { fixId: string }) {
  const standing = useStandingFixes()
  const fix = standing.data?.find((s) => s.fix_id === fixId)
  return fix ? <StandingSwitch fix={fix} /> : null
}

/** StandingFixList keeps approved fixes reachable after their check passes again. */
export function StandingFixList() {
  const standing = useStandingFixes()
  const on = standing.data?.filter((s) => s.enabled) ?? []
  if (on.length === 0) return null
  return (
    <ul className="flex flex-wrap gap-x-6 gap-y-2">
      {on.map((s) => (
        <li key={s.fix_id}>
          <StandingSwitch fix={s} name={s.title} />
        </li>
      ))}
    </ul>
  )
}

// ref: d52b5d97fc27
