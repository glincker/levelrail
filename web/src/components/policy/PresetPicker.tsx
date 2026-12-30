import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { usePolicyPresets } from '../../queries/deployCompliance'
import { POLICY_RULE_IDS, type PolicyRules } from '../../queries/deployPolicies'
import type { PolicyPreset } from '../../types/deployCompliance'
import { PRESETS_ID, ruleChanges } from './ruleChanges'

const KNOWN = ['start_safe', 'production', 'strict'] as const

export function PresetPicker({
  current,
  disabled,
  onApply,
}: Readonly<{
  /** The rules as they stand in the editor now. */
  current: PolicyRules
  disabled: boolean
  onApply: (rules: PolicyRules) => void
}>) {
  const { t } = useTranslation('deployPolicies')
  const presets = usePolicyPresets().data ?? []
  const [asking, setAsking] = useState<PolicyPreset | null>(null)
  const shown = KNOWN.flatMap((id) => presets.find((p) => p.id === id) ?? [])
  if (shown.length === 0) return null

  function pick(preset: PolicyPreset) {
    const replaces =
      POLICY_RULE_IDS.some((id) => (current[id]?.mode ?? 'off') !== 'off') &&
      ruleChanges(current, preset.rules).length > 0
    if (replaces) setAsking(preset)
    else onApply(preset.rules)
  }

  return (
    <section
      id={PRESETS_ID}
      tabIndex={-1}
      aria-label={t('presets.title')}
      className="space-y-2"
    >
      <h2 className="text-sm font-medium">{t('presets.title')}</h2>
      <ul className="grid gap-2 sm:grid-cols-3">
        {shown.map((p) => (
          <li key={p.id}>
            <button
              type="button"
              disabled={disabled}
              className="h-full w-full rounded-lg border border-border p-3 text-left hover:bg-muted/60 focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50"
              onClick={() => {
                pick(p)
              }}
            >
              <span className="block text-sm font-medium">
                {t(`presets.${p.id}.title`)}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t(`presets.${p.id}.hint`)}
              </span>
            </button>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('presets.note')}</p>
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t('presets.confirmTitle', {
          name: asking ? t(`presets.${asking.id}.title`) : '',
        })}
        description={t('presets.confirmBody')}
        confirmLabel={t('presets.replace')}
        onConfirm={() => {
          if (asking) onApply(asking.rules)
          setAsking(null)
        }}
      >
        <ul className="max-h-60 space-y-0.5 overflow-y-auto text-sm">
          {asking
            ? ruleChanges(current, asking.rules).map((c) => (
                <li key={c.id} className="wrap-anywhere">
                  {t('presets.change', {
                    rule: t(`rules.${c.id}.title`),
                    from: t(`mode.${c.from}`),
                    to: t(`mode.${c.to}`),
                  })}
                </li>
              ))
            : null}
        </ul>
      </ConfirmDialog>
    </section>
  )
}

// ref: 6690ac2d1d47
