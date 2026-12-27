import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import {
  useAppRollout,
  useResetRolloutPolicy,
  useSaveRolloutPolicy,
  type RolloutPolicy,
} from '../queries/appRollout'
import { InfoTip } from './kit'
import { PresetPicker } from './settingsKit/PresetPicker'
import { RolloutPresetMark, RolloutPreview } from './RolloutPreview'
import {
  matchRolloutPreset,
  ROLLOUT_PRESETS,
  rolloutShape,
} from '../lib/rolloutPresets'

type Field = keyof RolloutPolicy
const DURATION_FIELDS: Field[] = [
  'progress_deadline',
  'min_ready',
  'drain_delay',
]
const FIELDS: Field[] = [
  'max_surge',
  'max_unavailable',
  'min_available',
  ...DURATION_FIELDS,
]

const MAX_PERCENT = 100
const VALUE_PATTERN = /^\d+%?$/
const DURATION_PATTERN = /^(0|(\d+(\.\d+)?(ns|us|ms|s|m|h))+)$/

type FieldError = 'format' | 'percent' | 'duration' | null

// Mirrors the server rules: a count or percent, or a non-negative duration.
function checkValue(field: Field, raw: string): FieldError {
  const v = raw.trim()
  if (v === '') return null
  if (DURATION_FIELDS.includes(field))
    return DURATION_PATTERN.test(v) ? null : 'duration'
  if (!VALUE_PATTERN.test(v)) return 'format'
  if (v.endsWith('%') && Number(v.slice(0, -1)) > MAX_PERCENT) return 'percent'
  return null
}

const MARK_REPLICAS = 4
const CURRENT_ID = 'current'

const isZeroValue = (raw: string) => /^0+%?$/.test(raw.trim())

const PRESET_FIELDS: Field[] = ['max_surge', 'max_unavailable', 'min_available']

function pick(policy: RolloutPolicy): RolloutPolicy {
  const out: RolloutPolicy = {}
  for (const f of PRESET_FIELDS) out[f] = policy[f] ?? ''
  return out
}

function PolicyForm({
  appName,
  initial,
  replicas,
  defaults,
}: {
  appName: string
  initial: RolloutPolicy
  replicas: number
  defaults?: { max_surge: number; max_unavailable: number }
}) {
  const { t } = useTranslation('deploys')
  const save = useSaveRolloutPolicy(appName)
  const reset = useResetRolloutPolicy(appName)
  const [draft, setDraft] = useState<RolloutPolicy>(initial)
  const [baseline, setBaseline] = useState<RolloutPolicy>(initial)
  const busy = save.isPending || reset.isPending
  const errors = FIELDS.map((f) => checkValue(f, draft[f] ?? ''))
  const bothZero =
    isZeroValue(draft.max_surge ?? '') &&
    isZeroValue(draft.max_unavailable ?? '')
  const valid = errors.every((e) => e === null) && !bothZero
  const dirty = FIELDS.some(
    (f) => (draft[f] ?? '').trim() !== (baseline[f] ?? '').trim(),
  )

  const guard = useUnsavedGuard(dirty)

  const initialPreset = matchRolloutPreset(baseline)
  const draftPreset = matchRolloutPreset(draft)
  const sameAsBaseline = [
    'max_surge',
    'max_unavailable',
    'min_available',
  ].every(
    (f) =>
      (draft[f as Field] ?? '').trim() === (baseline[f as Field] ?? '').trim(),
  )
  // The saved value is its own card only when it matches no preset.
  const selected =
    draftPreset ??
    (initialPreset === null && sameAsBaseline ? CURRENT_ID : null)
  const presetName = t(
    `rolloutPolicy.presets.${selected === null ? 'custom' : selected}.name`,
  )
  const options = [
    ...ROLLOUT_PRESETS.map((p) => ({
      id: p.id,
      name: t(`rolloutPolicy.presets.${p.id}.name`),
      hint: t(`rolloutPolicy.presets.${p.id}.hint`),
      visual: (
        <RolloutPresetMark shape={rolloutShape(p.values, MARK_REPLICAS)} />
      ),
    })),
    ...(initialPreset === null
      ? [
          {
            id: CURRENT_ID,
            name: t('rolloutPolicy.presets.current.name'),
            hint: t('rolloutPolicy.presets.current.hint'),
            visual: (
              <RolloutPresetMark
                shape={rolloutShape(baseline, MARK_REPLICAS, defaults)}
              />
            ),
          },
        ]
      : []),
  ]

  function onPick(id: string) {
    if (id === CURRENT_ID) {
      setDraft({ ...draft, ...pick(baseline) })
      return
    }
    const preset = ROLLOUT_PRESETS.find((p) => p.id === id)
    if (preset) setDraft({ ...draft, ...preset.values })
  }

  function fail(error: Error) {
    toast.add({
      title: t('rolloutPolicy.saveFailed'),
      description: error.message,
      type: 'error',
    })
  }

  function onSave() {
    const trimmed: RolloutPolicy = {}
    for (const f of FIELDS) {
      const v = (draft[f] ?? '').trim()
      // An empty timing field is sent so the server clears it.
      if (v || DURATION_FIELDS.includes(f)) trimmed[f] = v
    }
    save.mutate(trimmed, {
      onSuccess: () => {
        setBaseline(trimmed)
        toast.add({ title: t('rolloutPolicy.saved'), type: 'success' })
      },
      onError: fail,
    })
  }

  function onReset() {
    reset.mutate(undefined, {
      onSuccess: () => {
        setDraft({})
        setBaseline({})
        toast.add({ title: t('rolloutPolicy.resetDone'), type: 'success' })
      },
      onError: fail,
    })
  }

  return (
    <CardContent className="space-y-3">
      {guard}
      <p className="text-sm text-muted-foreground">{t('rolloutPolicy.hint')}</p>
      <PresetPicker
        label={t('rolloutPolicy.presets.label')}
        options={options}
        selected={selected}
        disabled={busy}
        onPick={onPick}
        preview={
          <RolloutPreview
            shape={rolloutShape(draft, replicas, defaults)}
            replicas={replicas}
          />
        }
      >
        <div className="flex flex-wrap items-start gap-3">
          {FIELDS.map((f, i) => {
            const err = errors[i]
            const duration = DURATION_FIELDS.includes(f)
            return (
              <div key={f} className="space-y-1">
                <Label htmlFor={`rollout-${f}`}>
                  {t(`rolloutPolicy.${f}`)}
                </Label>
                <Input
                  id={`rollout-${f}`}
                  className="w-28"
                  value={draft[f] ?? ''}
                  placeholder={t(
                    duration
                      ? 'rolloutPolicy.durationPlaceholder'
                      : 'rolloutPolicy.placeholder',
                  )}
                  disabled={busy}
                  aria-invalid={err !== null}
                  aria-describedby={`rollout-${f}-msg`}
                  onChange={(e) => setDraft({ ...draft, [f]: e.target.value })}
                />
                <p
                  id={`rollout-${f}-msg`}
                  role={err ? 'alert' : undefined}
                  className={
                    err
                      ? 'text-xs text-destructive'
                      : 'text-xs text-muted-foreground'
                  }
                >
                  {err
                    ? t(`rolloutPolicy.error.${err}`)
                    : t(
                        duration
                          ? 'rolloutPolicy.durationFormat'
                          : 'rolloutPolicy.format',
                      )}
                </p>
              </div>
            )
          })}
        </div>
      </PresetPicker>
      <div className="flex flex-wrap items-center gap-3">
        <Button
          type="button"
          size="sm"
          disabled={busy || !dirty || !valid}
          onClick={onSave}
        >
          {t('rolloutPolicy.save')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={onReset}
        >
          {t('rolloutPolicy.reset')}
        </Button>
        <span className="text-xs text-muted-foreground">
          {t('rolloutPolicy.presets.now', { name: presetName })}
        </span>
      </div>
      {bothZero ? (
        <p role="alert" className="text-xs text-destructive">
          {t('rolloutPolicy.error.bothZero')}
        </p>
      ) : null}
    </CardContent>
  )
}

/** RolloutPolicyCard edits the rolling-update surge and availability budget, same block as app.yaml rollout. */
export function RolloutPolicyCard({ appName }: { appName: string }) {
  const { t } = useTranslation('deploys')
  const { data, isPending } = useAppRollout(appName)
  if (isPending) return <CardSkeleton titleWidth="w-56" rows={2} />
  // null means an older server without the route: nothing to edit.
  if (!data) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5 text-muted-foreground" />
          {t('rolloutPolicy.title')}
          <InfoTip label={t('rolloutPolicy.infoLabel')}>
            {t('rolloutPolicy.infoBody')}
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <PolicyForm
        key={appName}
        appName={appName}
        initial={data.policy ?? {}}
        replicas={data.replicas}
        defaults={data.resolved}
      />
    </Card>
  )
}
