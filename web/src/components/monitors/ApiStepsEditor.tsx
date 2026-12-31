import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { emptyStep, STEP_METHODS, type StepDraft } from '../../lib/monitorSteps'
import type { MonitorStep } from '../../types/monitor'

function StepFields({
  draft,
  stored,
  onChange,
}: {
  draft: StepDraft
  stored: MonitorStep | undefined
  onChange: (patch: Partial<StepDraft>) => void
}) {
  const { t } = useTranslation('monitors')
  const id = useId()
  const headerNames = stored?.header_names ?? []
  const hasBody = stored?.has_body === true
  const keep = t('form.steps.stored')
  return (
    <div className="flex flex-wrap items-end gap-3">
      <div className="min-w-36 flex-1 space-y-1">
        <Label htmlFor={`${id}-name`}>{t('form.steps.name')}</Label>
        <Input
          id={`${id}-name`}
          required
          maxLength={40}
          pattern="[A-Za-z0-9 ._\-]{1,40}"
          value={draft.name}
          onChange={(e) => {
            onChange({ name: e.target.value })
          }}
        />
      </div>
      <div className="space-y-1">
        <Label htmlFor={`${id}-method`}>{t('form.steps.method')}</Label>
        <NativeSelect
          id={`${id}-method`}
          value={draft.method}
          onChange={(e) => {
            onChange({
              method: STEP_METHODS.find((m) => m === e.target.value) ?? 'GET',
            })
          }}
        >
          {STEP_METHODS.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </NativeSelect>
      </div>
      <div className="basis-full space-y-1">
        <Label htmlFor={`${id}-url`}>{t('form.url')}</Label>
        <Input
          id={`${id}-url`}
          type="url"
          required
          placeholder={t('form.urlPlaceholder')}
          value={draft.url}
          onChange={(e) => {
            onChange({ url: e.target.value })
          }}
        />
      </div>
      <div className="basis-full space-y-1">
        <Label htmlFor={`${id}-headers`}>{t('form.steps.headers')}</Label>
        <Textarea
          id={`${id}-headers`}
          autoComplete="off"
          spellCheck={false}
          placeholder={
            headerNames.length ? keep : 'Authorization: Bearer {{token}}'
          }
          value={draft.headers}
          onChange={(e) => {
            onChange({ headers: e.target.value })
          }}
        />
        {headerNames.length ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <span className="break-all">
              {t('form.steps.headerNames', { names: headerNames.join(', ') })}
            </span>
            <span className="flex items-center gap-2">
              <Checkbox
                id={`${id}-clear-headers`}
                checked={draft.clearHeaders}
                onCheckedChange={(v) => {
                  onChange({ clearHeaders: v })
                }}
              />
              <Label htmlFor={`${id}-clear-headers`}>
                {t('form.steps.clearHeaders')}
              </Label>
            </span>
          </div>
        ) : null}
      </div>
      <div className="basis-full space-y-1">
        <Label htmlFor={`${id}-body`}>{t('form.steps.body')}</Label>
        <Textarea
          id={`${id}-body`}
          spellCheck={false}
          placeholder={hasBody ? keep : undefined}
          value={draft.body}
          onChange={(e) => {
            onChange({ body: e.target.value })
          }}
        />
        {hasBody ? (
          <div className="flex items-center gap-2 text-xs">
            <Checkbox
              id={`${id}-clear-body`}
              checked={draft.clearBody}
              onCheckedChange={(v) => {
                onChange({ clearBody: v })
              }}
            />
            <Label htmlFor={`${id}-clear-body`}>
              {t('form.steps.clearBody')}
            </Label>
          </div>
        ) : null}
      </div>
      <div className="min-w-40 flex-1 space-y-1">
        <Label htmlFor={`${id}-expect`}>{t('form.steps.expect')}</Label>
        <Input
          id={`${id}-expect`}
          placeholder="200-399"
          value={draft.expect}
          onChange={(e) => {
            onChange({ expect: e.target.value })
          }}
        />
      </div>
      <div className="min-w-40 flex-1 space-y-1">
        <Label htmlFor={`${id}-contains`}>{t('form.steps.contains')}</Label>
        <Input
          id={`${id}-contains`}
          value={draft.contains}
          onChange={(e) => {
            onChange({ contains: e.target.value })
          }}
        />
      </div>
      <div className="min-w-48 flex-1 space-y-1">
        <Label htmlFor={`${id}-json`}>{t('form.steps.json')}</Label>
        <Textarea
          id={`${id}-json`}
          spellCheck={false}
          placeholder="items.0.id = 42"
          value={draft.json}
          onChange={(e) => {
            onChange({ json: e.target.value })
          }}
        />
      </div>
      <div className="min-w-48 flex-1 space-y-1">
        <Label htmlFor={`${id}-capture`}>{t('form.steps.capture')}</Label>
        <Textarea
          id={`${id}-capture`}
          spellCheck={false}
          placeholder="token = json:data.token"
          value={draft.capture}
          onChange={(e) => {
            onChange({ capture: e.target.value })
          }}
        />
      </div>
    </div>
  )
}

export function ApiStepsEditor({
  steps,
  stored,
  onChange,
}: {
  steps: StepDraft[]
  stored: MonitorStep[] | undefined
  onChange: (next: StepDraft[]) => void
}) {
  const { t } = useTranslation('monitors')
  return (
    <div className="basis-full space-y-3">
      <p className="text-xs text-muted-foreground">
        {t('form.steps.hint', { example: '{{name}}' })}
      </p>
      {steps.map((d, i) => (
        <fieldset
          key={d.key}
          className="space-y-2 rounded-lg border border-border p-3"
        >
          <legend className="px-1 text-sm font-medium">
            {t('form.steps.step', { n: i + 1 })}
          </legend>
          <StepFields
            draft={d}
            stored={stored?.find((s) => s.name === d.name)}
            onChange={(patch) => {
              onChange(
                steps.map((s) => (s.key === d.key ? { ...s, ...patch } : s)),
              )
            }}
          />
          {steps.length > 1 ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                onChange(steps.filter((s) => s.key !== d.key))
              }}
            >
              <TrashGlassIcon className="size-5" aria-hidden="true" />
              {t('form.steps.remove', { n: i + 1 })}
            </Button>
          ) : null}
        </fieldset>
      ))}
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          onChange([
            ...steps,
            emptyStep(Math.max(0, ...steps.map((s) => s.key)) + 1),
          ])
        }}
      >
        <PlusGlassIcon className="size-5" aria-hidden="true" />
        {t('form.steps.add')}
      </Button>
    </div>
  )
}

// ref: adeb9d799d44
