import { LayersGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  PRESSURE_CRITICAL_PERCENT,
  PRESSURE_WARN_PERCENT,
} from '../nodes/pressureLevels'
import type { UsageMode } from './useUsageLayer'
import {
  LAYER_IDS,
  type LayerId,
  type LayerState,
} from '../../lib/canvasLayers'

const USAGE_MODES: readonly UsageMode[] = ['off', 'cpu', 'memory']

// A fieldset of checkboxes: display only, never a permission.
export function InfraCanvasLayersMenu({
  state,
  showEmpty,
  present,
  onToggle,
  onShowEmpty,
  latency,
  onLatency,
  hidden = 0,
  failing = 0,
  onReveal,
  usageMode,
  onUsageMode,
}: {
  state: LayerState
  showEmpty: boolean
  // Layers that have at least one node, so empty projects do not list noise.
  present: ReadonlySet<LayerId>
  onToggle: (id: LayerId) => void
  onShowEmpty: (on: boolean) => void
  latency?: boolean
  onLatency?: () => void
  // Phones fold the hidden chip into a badge on the button.
  hidden?: number
  failing?: number
  onReveal?: () => void
  usageMode?: UsageMode
  onUsageMode?: (mode: UsageMode) => void
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const ids = LAYER_IDS.filter((id) => present.has(id) || state.layers[id])
  const buttonLabel =
    hidden === 0
      ? t('layers.title')
      : failing > 0
        ? t('layers.buttonHiddenFailing', { hidden, failing })
        : t('layers.buttonHidden', { hidden })
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant="ghost"
            size="sm"
            className="relative max-sm:h-11"
            aria-label={buttonLabel}
          />
        }
      >
        <LayersGlassIcon className="size-4" aria-hidden="true" />
        {t('layers.title')}
        {hidden > 0 ? (
          <span
            aria-hidden="true"
            className={cn(
              'ml-1 inline-flex min-w-5 items-center justify-center rounded-full border px-1 text-xs font-medium sm:hidden',
              failing > 0
                ? cn(TONE.danger.soft, TONE.danger.border, TONE.danger.text)
                : 'border-border bg-card text-muted-foreground',
            )}
          >
            {hidden}
          </span>
        ) : null}
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        scrim={false}
        className="w-56 gap-2 p-3"
      >
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-sm font-medium">
            {t('layers.title')}
          </legend>
          {ids.map((id) => (
            <label key={id} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={state.layers[id]}
                onCheckedChange={() => onToggle(id)}
              />
              {t(`layers.kind.${id}`)}
            </label>
          ))}
          <label className="mt-1 flex items-center gap-2 border-t border-border pt-2 text-sm">
            <Checkbox checked={showEmpty} onCheckedChange={onShowEmpty} />
            {t('layers.showEmpty')}
          </label>
          {onLatency ? (
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={latency !== false}
                onCheckedChange={onLatency}
              />
              {t('layers.latency')}
            </label>
          ) : null}
          {usageMode && onUsageMode ? (
            <div
              role="radiogroup"
              aria-label={t('usage.title')}
              className="mt-1 flex flex-col gap-1.5 border-t border-border pt-2"
            >
              <span className="text-sm">{t('usage.title')}</span>
              <div className="flex gap-1">
                {USAGE_MODES.map((m) => (
                  <Button
                    key={m}
                    type="button"
                    role="radio"
                    aria-checked={usageMode === m}
                    variant={usageMode === m ? 'secondary' : 'ghost'}
                    size="sm"
                    className="flex-1"
                    onClick={() => onUsageMode(m)}
                  >
                    {t(`usage.mode.${m}`)}
                  </Button>
                ))}
              </div>
              {usageMode !== 'off' ? (
                <ul className="flex flex-col gap-1 text-xs text-muted-foreground">
                  <li className="flex items-center gap-1.5">
                    <span
                      aria-hidden="true"
                      className={cn('size-2.5 rounded-sm', TONE.warning.solid)}
                    />
                    {t('usage.legend.warn', { percent: PRESSURE_WARN_PERCENT })}
                  </li>
                  <li className="flex items-center gap-1.5">
                    <span
                      aria-hidden="true"
                      className={cn('size-2.5 rounded-sm', TONE.danger.solid)}
                    />
                    {t('usage.legend.critical', {
                      percent: PRESSURE_CRITICAL_PERCENT,
                    })}
                  </li>
                </ul>
              ) : null}
            </div>
          ) : null}
        </fieldset>
        {hidden > 0 && onReveal ? (
          <Button
            variant="outline"
            size="sm"
            className="sm:hidden"
            onClick={onReveal}
          >
            {t('layers.showAll')}
          </Button>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: b66968caa4b0
