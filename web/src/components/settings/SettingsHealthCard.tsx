import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityGlassIcon, ChevronDownGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { cn } from '@/lib/utils'
import { FixAction } from '../fixit/FixAction'
import { useSettingsFixes } from '../../queries/fixit'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { LoadError } from '../LoadError'
import { ApiError } from '../../lib/apiError'
import { ClipReveal } from '@/components/ui/ClipReveal'

/** Segmented score bar: one segment per check, lit when the check passes. */
function ScoreBar({ passing, total }: { passing: number; total: number }) {
  return (
    <div aria-hidden="true" className="flex w-28 gap-0.5">
      {Array.from({ length: total }, (_, i) => (
        <span
          key={i}
          className={cn(
            'h-2 flex-1 rounded-xs',
            i < passing ? 'bg-tone-success-solid' : 'bg-tone-warning-solid',
          )}
        />
      ))}
    </div>
  )
}

/** Every misconfiguration the control plane can detect itself: failing rows first, passing checks folded away. */
export function SettingsHealthCard({ children }: { children?: ReactNode }) {
  const { t } = useTranslation('fixit')
  const { t: ts } = useTranslation(['settings', 'settingsSections'])
  const { data, isPending, isError, error, refetch } = useSettingsFixes()
  const [showPassing, setShowPassing] = useState(false)
  const fixes = data ?? []
  const failing = fixes.filter((f) => f.failing)
  const healthy = fixes.filter((f) => !f.failing)

  // A failed load is not a clean bill of health. 403 and 501 stay quiet.
  const unloaded = isError && !data
  const hidden =
    unloaded &&
    error instanceof ApiError &&
    (error.status === 403 || error.status === 501)
  if (hidden && !children) return null

  // No summary when unloaded, so the section cannot fold the error away.
  const summary = isPending
    ? t('settingsHealth.loading')
    : unloaded
      ? undefined
      : failing.length > 0
        ? t('settingsHealth.summary', {
            failing: failing.length,
            total: fixes.length,
          })
        : t('settingsHealth.allGood')

  return (
    <SettingsSection
      id="health"
      icon={<ActivityGlassIcon size="1.4em" />}
      title={ts('general.sections.health.title', { ns: 'settingsSections' })}
      summary={summary}
      attention={failing.length > 0 && summary ? { label: summary } : undefined}
      status={
        isPending || fixes.length === 0 ? null : (
          <>
            <ScoreBar passing={healthy.length} total={fixes.length} />
            <span className="text-sm text-foreground tabular-nums">
              {t('settingsHealth.score', {
                passing: healthy.length,
                total: fixes.length,
              })}
            </span>
          </>
        )
      }
    >
      <div id="settings-health" className="space-y-2 px-4 py-3">
        {children}
        {unloaded && !hidden ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : null}
        {!isPending && !unloaded && fixes.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {ts('general.sections.health.empty', { ns: 'settingsSections' })}
          </p>
        ) : null}
        {failing.map((f) => (
          <FixAction key={f.id} fix={f} compact />
        ))}
        {healthy.length > 0 ? (
          <div>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-expanded={showPassing}
              aria-controls="settings-health-passing"
              onClick={() => {
                setShowPassing(!showPassing)
              }}
            >
              <TelemetryLed state="ok" />
              {t('settingsHealth.passingLine', { count: healthy.length })}
              <ChevronDownGlassIcon
                size="1.4em"
                aria-hidden="true"
                className={cn(
                  'transition-transform motion-reduce:transition-none',
                  showPassing && 'rotate-180',
                )}
              />
            </Button>
            {showPassing ? (
              <ul
                id="settings-health-passing"
                className="mt-1 grid gap-x-4 gap-y-1 pl-2 sm:grid-cols-2"
              >
                {healthy.map((f) => (
                  <li
                    key={f.id}
                    className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground"
                  >
                    <TelemetryLed state="ok" />
                    <span className="truncate">
                      <ClipReveal text={f.detail || f.title} />
                      {f.title}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
      </div>
    </SettingsSection>
  )
}
