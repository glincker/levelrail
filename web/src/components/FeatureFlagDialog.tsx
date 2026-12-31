import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useTranslation } from 'react-i18next'
import { Controller, useForm } from 'react-hook-form'
import { z } from 'zod'
import {
  CirclePlusGlassIcon,
  PencilGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import {
  useCreateFeatureFlag,
  useEvaluateFeatureFlag,
  useUpdateFeatureFlag,
} from '../queries/featureFlags'
import type {
  FeatureFlag,
  FeatureFlagOperator,
  FeatureFlagRequest,
  FeatureFlagRule,
} from '../types/featureFlags'

const KEY_REGEX = /^[a-z0-9_-]+$/

function featureFlagSchema(messages: {
  keyRequired: string
  keyFormat: string
  nameRequired: string
}) {
  return z.object({
    key: z
      .string()
      .trim()
      .min(1, messages.keyRequired)
      .regex(KEY_REGEX, messages.keyFormat),
    name: z.string().trim().min(1, messages.nameRequired),
    description: z.string().trim(),
    enabled: z.boolean(),
    rolloutPercentage: z.number().min(0).max(100),
  })
}

type FeatureFlagFormValues = z.infer<ReturnType<typeof featureFlagSchema>>

const DEFAULT_VALUES: FeatureFlagFormValues = {
  key: '',
  name: '',
  description: '',
  enabled: true,
  rolloutPercentage: 100,
}

const MAX_RULES = 10

interface EnvRow {
  id: number
  name: string
  on: boolean
}

interface RuleRow {
  id: number
  attribute: string
  operator: FeatureFlagOperator
  values: string
}

function envRowsOf(flag?: FeatureFlag): EnvRow[] {
  return Object.entries(flag?.environments ?? {}).map(([name, on], id) => ({
    id,
    name,
    on,
  }))
}

function ruleRowsOf(flag?: FeatureFlag): RuleRow[] {
  return (flag?.rules ?? []).map((rule, id) => ({
    id,
    attribute: rule.attribute,
    operator: rule.operator,
    values: rule.values.join('\n'),
  }))
}

function nextId(rows: { id: number }[]): number {
  return rows.reduce((max, row) => Math.max(max, row.id + 1), 0)
}

function toEnvironments(rows: EnvRow[]): Record<string, boolean> {
  return Object.fromEntries(
    rows
      .filter((row) => row.name.trim() !== '')
      .map((row) => [row.name.trim(), row.on]),
  )
}

function toRules(rows: RuleRow[]): FeatureFlagRule[] {
  return rows
    .filter((row) => row.attribute.trim() !== '' || row.values.trim() !== '')
    .map((row) => ({
      attribute: row.attribute.trim(),
      operator: row.operator,
      // Kept verbatim: a value may hold commas or surrounding spaces.
      values: row.values.split('\n').filter((v) => v !== ''),
    }))
}

function duplicateEnvName(rows: EnvRow[]): string | undefined {
  const names = rows.map((row) => row.name.trim()).filter(Boolean)
  return names.find((name, i) => names.indexOf(name) !== i)
}

// One "name=value" per line; lines without a name are ignored.
function parseAttributes(text: string): Record<string, string> {
  return Object.fromEntries(
    text.split('\n').flatMap((line) => {
      const at = line.indexOf('=')
      const name = line.slice(0, at).trim()
      return at > 0 && name ? [[name, line.slice(at + 1).trim()]] : []
    }),
  )
}

function TargetingEditor({
  envRows,
  setEnvRows,
  ruleRows,
  setRuleRows,
}: {
  envRows: EnvRow[]
  setEnvRows: (rows: EnvRow[]) => void
  ruleRows: RuleRow[]
  setRuleRows: (rows: RuleRow[]) => void
}) {
  const { t } = useTranslation('common')
  const patchEnv = (id: number, patch: Partial<EnvRow>) =>
    setEnvRows(envRows.map((r) => (r.id === id ? { ...r, ...patch } : r)))
  const patchRule = (id: number, patch: Partial<RuleRow>) =>
    setRuleRows(ruleRows.map((r) => (r.id === id ? { ...r, ...patch } : r)))
  const duplicate = duplicateEnvName(envRows)

  return (
    <>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">
          {t('featureFlagTargeting.envTitle')}
        </legend>
        <p className="text-xs text-muted-foreground">
          {t('featureFlagTargeting.envHelp')}
        </p>
        {envRows.map((row) => (
          <div key={row.id} className="flex items-center gap-2">
            <Input
              value={row.name}
              maxLength={64}
              aria-label={t('featureFlagTargeting.envName')}
              placeholder={t('featureFlagTargeting.envName')}
              onChange={(e) => patchEnv(row.id, { name: e.target.value })}
            />
            <Switch
              checked={row.on}
              aria-label={t('featureFlagTargeting.envOn')}
              onCheckedChange={(on) => patchEnv(row.id, { on })}
            />
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-label={t('featureFlagTargeting.removeEnv')}
              onClick={() => setEnvRows(envRows.filter((r) => r.id !== row.id))}
            >
              <XGlassIcon className="size-4" aria-hidden="true" />
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            setEnvRows([
              ...envRows,
              { id: nextId(envRows), name: '', on: true },
            ])
          }
        >
          {t('featureFlagTargeting.addEnv')}
        </Button>
        {duplicate ? (
          <p role="alert" className="text-sm text-destructive">
            {t('featureFlagTargeting.envDuplicate', { name: duplicate })}
          </p>
        ) : null}
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">
          {t('featureFlagTargeting.rulesTitle')}
        </legend>
        <p className="text-xs text-muted-foreground">
          {t('featureFlagTargeting.rulesHelp')}
        </p>
        {ruleRows.map((row) => (
          <div key={row.id} className="flex flex-wrap items-center gap-2">
            <Input
              className="w-32"
              value={row.attribute}
              maxLength={64}
              aria-label={t('featureFlagTargeting.attribute')}
              placeholder={t('featureFlagTargeting.attribute')}
              onChange={(e) => patchRule(row.id, { attribute: e.target.value })}
            />
            <NativeSelect
              value={row.operator}
              aria-label={t('featureFlagTargeting.operator')}
              onChange={(e) =>
                patchRule(row.id, {
                  operator: e.target.value === 'in' ? 'in' : 'equals',
                })
              }
            >
              <option value="equals">{t('featureFlagTargeting.equals')}</option>
              <option value="in">{t('featureFlagTargeting.inList')}</option>
            </NativeSelect>
            <Textarea
              className="min-w-32 flex-1"
              rows={2}
              value={row.values}
              aria-label={t('featureFlagTargeting.values')}
              placeholder={t('featureFlagTargeting.values')}
              onChange={(e) => patchRule(row.id, { values: e.target.value })}
            />
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-label={t('featureFlagTargeting.removeRule')}
              onClick={() =>
                setRuleRows(ruleRows.filter((r) => r.id !== row.id))
              }
            >
              <XGlassIcon className="size-4" aria-hidden="true" />
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={ruleRows.length >= MAX_RULES}
          onClick={() =>
            setRuleRows([
              ...ruleRows,
              {
                id: nextId(ruleRows),
                attribute: '',
                operator: 'equals',
                values: '',
              },
            ])
          }
        >
          {t('featureFlagTargeting.addRule')}
        </Button>
      </fieldset>
    </>
  )
}

// Asks the real evaluate route, so it tests the saved flag, not unsaved edits.
function TryFlag({ flagKey }: { flagKey: string }) {
  const { t } = useTranslation('common')
  const evaluate = useEvaluateFeatureFlag(flagKey)
  const [environment, setEnvironment] = useState('')
  const [identifier, setIdentifier] = useState('')
  const [attributes, setAttributes] = useState('')

  return (
    <fieldset className="space-y-2 border-t border-border pt-4">
      <legend className="text-sm font-medium">
        {t('featureFlagTargeting.tryTitle')}
      </legend>
      <p className="text-xs text-muted-foreground">
        {t('featureFlagTargeting.tryHelp')}
      </p>
      <div className="flex flex-wrap gap-2">
        <Input
          className="min-w-32 flex-1"
          value={environment}
          aria-label={t('featureFlagTargeting.envName')}
          placeholder={t('featureFlagTargeting.envName')}
          onChange={(e) => setEnvironment(e.target.value)}
        />
        <Input
          className="min-w-32 flex-1"
          value={identifier}
          aria-label={t('featureFlagTargeting.identifier')}
          placeholder={t('featureFlagTargeting.identifier')}
          onChange={(e) => setIdentifier(e.target.value)}
        />
      </div>
      <Textarea
        rows={2}
        value={attributes}
        aria-label={t('featureFlagTargeting.tryAttributes')}
        placeholder={t('featureFlagTargeting.tryAttributes')}
        onChange={(e) => setAttributes(e.target.value)}
      />
      <div className="flex items-center gap-3">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={evaluate.isPending}
          onClick={() =>
            evaluate.mutate({
              environment: environment.trim(),
              identifier: identifier.trim(),
              attributes: parseAttributes(attributes),
            })
          }
        >
          {t('featureFlagTargeting.tryRun')}
        </Button>
        <p role="status" className="text-sm font-medium">
          {evaluate.isSuccess
            ? t(
                evaluate.data
                  ? 'featureFlagTargeting.tryOn'
                  : 'featureFlagTargeting.tryOff',
              )
            : null}
        </p>
      </div>
      {evaluate.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {evaluate.error.message}
        </p>
      ) : null}
    </fieldset>
  )
}

export function FeatureFlagDialog({
  appName,
  flag,
}: {
  appName: string
  flag?: FeatureFlag
}) {
  const { t } = useTranslation('common')
  const [open, setOpen] = useState(false)
  // null until edited, so a save leaves untouched targeting as the server has it.
  const [envEdits, setEnvRows] = useState<EnvRow[] | null>(null)
  const [ruleEdits, setRuleRows] = useState<RuleRow[] | null>(null)
  const envRows = envEdits ?? envRowsOf(flag)
  const ruleRows = ruleEdits ?? ruleRowsOf(flag)
  const isEdit = flag !== undefined
  const createFlag = useCreateFeatureFlag(appName)
  const updateFlag = useUpdateFeatureFlag(appName)
  const mutation = isEdit ? updateFlag : createFlag

  const defaultValues: FeatureFlagFormValues = flag
    ? {
        key: flag.key,
        name: flag.name,
        description: flag.description ?? '',
        enabled: flag.enabled,
        rolloutPercentage: flag.rollout_percentage,
      }
    : DEFAULT_VALUES

  const { control, register, handleSubmit, formState, reset } =
    useForm<FeatureFlagFormValues>({
      resolver: zodResolver(
        featureFlagSchema({
          keyRequired: t('flagsUi.keyRequired'),
          keyFormat: t('flagsUi.keyFormat'),
          nameRequired: t('flagsUi.nameRequired'),
        }),
      ),
      defaultValues,
    })

  function handleOpenChange(next: boolean) {
    setOpen(next)
    // Reset on open too, so a save never writes back values that changed since mount.
    reset(defaultValues)
    setEnvRows(null)
    setRuleRows(null)
    if (!next) {
      mutation.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    if (envEdits && duplicateEnvName(envEdits)) return
    const req: FeatureFlagRequest = {
      key: values.key.trim(),
      name: values.name.trim(),
      description: values.description.trim(),
      enabled: values.enabled,
      rollout_percentage: values.rolloutPercentage,
      environments: envEdits ? toEnvironments(envEdits) : undefined,
      rules: ruleEdits ? toRules(ruleEdits) : undefined,
    }
    const onSuccess = () => {
      handleOpenChange(false)
      toast.add({
        title: isEdit ? t('flagsUi.updated') : t('flagsUi.created'),
        type: 'success',
      })
    }
    if (isEdit) {
      updateFlag.mutate({ id: flag.id, req }, { onSuccess })
    } else {
      createFlag.mutate(req, { onSuccess })
    }
  })

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      trigger={
        <DialogTrigger
          render={
            isEdit ? (
              <Button variant="outline" size="sm">
                <PencilGlassIcon className="size-5" aria-hidden="true" />
                {t('flagsUi.edit')}
              </Button>
            ) : (
              <Button size="sm">
                <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
                {t('flagsUi.createFlag')}
              </Button>
            )
          }
        />
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5">
            {isEdit ? (
              <PencilGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
            ) : (
              <CirclePlusGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
            )}
            {isEdit ? t('flagsUi.editTitle') : t('flagsUi.createTitle')}
          </DialogTitle>
          <DialogDescription>
            {t('flagsUi.dialogIntro')}{' '}
            <code>GET /api/v1/flags/evaluate/{'{key}'}</code>.{' '}
            {t('flagsUi.dialogOutro')}
          </DialogDescription>
        </ModalHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <Field>
            <FieldLabel htmlFor="flag-key">{t('flagsUi.key')}</FieldLabel>
            <Input
              id="flag-key"
              placeholder={t('flagsUi.keyPlaceholder')}
              disabled={isEdit}
              {...register('key')}
            />
            <FieldDescription>
              {isEdit ? t('flagsUi.keyLocked') : t('flagsUi.keyHelp')}
            </FieldDescription>
            <FieldError errors={[formState.errors.key]} />
          </Field>

          <Field>
            <FieldLabel htmlFor="flag-name">{t('flagsUi.name')}</FieldLabel>
            <Input
              id="flag-name"
              placeholder={t('flagsUi.namePlaceholder')}
              {...register('name')}
            />
            <FieldError errors={[formState.errors.name]} />
          </Field>

          <Field>
            <FieldLabel htmlFor="flag-description">
              {t('flagsUi.description')}
            </FieldLabel>
            <Textarea
              id="flag-description"
              placeholder={t('flagsUi.optional')}
              rows={2}
              {...register('description')}
            />
          </Field>

          <Field orientation="horizontal">
            <Controller
              control={control}
              name="enabled"
              render={({ field }) => (
                <Switch
                  id="flag-enabled"
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
            <FieldLabel htmlFor="flag-enabled">
              {t('flagsUi.enabled')}
            </FieldLabel>
          </Field>

          <Field>
            <FieldLabel htmlFor="flag-rollout">
              {t('flagsUi.percentage')}
            </FieldLabel>
            <Controller
              control={control}
              name="rolloutPercentage"
              render={({ field }) => (
                <Input
                  id="flag-rollout"
                  type="number"
                  min={0}
                  max={100}
                  step={1}
                  value={field.value}
                  onChange={(e) => field.onChange(Number(e.target.value))}
                />
              )}
            />
            <FieldDescription>{t('flagsUi.percentageHelp')}</FieldDescription>
            <FieldError errors={[formState.errors.rolloutPercentage]} />
          </Field>

          <TargetingEditor
            envRows={envRows}
            setEnvRows={setEnvRows}
            ruleRows={ruleRows}
            setRuleRows={setRuleRows}
          />

          {mutation.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {mutation.error.message}
            </p>
          ) : null}

          <ModalFooter>
            <Button type="submit" disabled={mutation.isPending}>
              {mutation.isPending
                ? isEdit
                  ? t('flagsUi.saving')
                  : t('flagsUi.creating')
                : isEdit
                  ? t('flagsUi.saveChanges')
                  : t('flagsUi.createFlag')}
            </Button>
          </ModalFooter>
        </form>
        {isEdit ? <TryFlag flagKey={flag.key} /> : null}
      </div>
    </ModalShell>
  )
}
