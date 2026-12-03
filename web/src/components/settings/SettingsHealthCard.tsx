import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityGlassIcon, ChevronDownGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { cn } from '@/lib/utils'
import { FixAction } from '../fixit/FixAction'
import { useSettingsFixes } from '../../queries/fixit'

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
export function SettingsHealthCard() {
  const { t } = useTranslation('fixit')
  const { data, isPending } = useSettingsFixes()
  const [showPassing, setShowPassing] = useState(false)
  const fixes = data ?? []
  const failing = fixes.filter((f) => f.failing)
  const healthy = fixes.filter((f) => !f.failing)

  return (
    <Card id="settings-health" size="sm">
      <CardHeader>
        <div className="flex items-center gap-3">
          <ActivityGlassIcon className="size-5 shrink-0" aria-hidden="true" />
          <CardTitle className="flex-1">{t('settingsHealth.title')}</CardTitle>
          {isPending ? (
            <span className="text-xs text-muted-foreground">
              {t('settingsHealth.loading')}
            </span>
          ) : (
            <>
              <ScoreBar passing={healthy.length} total={fixes.length} />
              <span className="font-mono text-xs text-foreground tabular-nums">
                {t('settingsHealth.score', {
                  passing: healthy.length,
                  total: fixes.length,
                })}
              </span>
            </>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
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
                    className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground"
                  >
                    <TelemetryLed state="ok" />
                    <span className="truncate" title={f.detail || f.title}>
                      {f.title}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
