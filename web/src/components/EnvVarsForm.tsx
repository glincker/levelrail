import { useEffect, useMemo, useState } from 'react'
import i18n from 'i18next'
import { envKeyProblem } from '../lib/formChecks'
import { useTranslation } from 'react-i18next'
import { toastUndo } from '@/components/ui/toast'
import { useFieldArray, useWatch, type Control } from 'react-hook-form'
import { z } from 'zod'
import { BracesGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { useAppForm } from '../hooks/useAppForm'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { useIsDemo } from '../hooks/useDemo'
import { diffEnvKeys, type DemoEnvDiff } from '../lib/demoSamples'
import { pastedEnv } from '../lib/envPaste'
import { DemoSampleEnvSaved } from './demo/DemoSampleResults'
import { EnvExportButton } from './EnvExportButton'
import { EnvPasteDialog } from './EnvPasteDialog'
import { EnvPendingDiff } from './EnvPendingDiff'
import { EnvValueWarning } from './env/EnvValueWarning'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldError, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { FormErrorSummary } from '@/components/ui/form-error-summary'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TruncatedText } from '@/components/ui/TruncatedText'

// A name filter only helps once the list no longer fits on a screen.
const FILTER_AFTER = 8

const envSchema = z
  .object({
    vars: z.array(
      z.object({
        key: z
          .string()
          .trim()
          .min(1, { error: () => i18n.t('formChecks:keyRequired') }),
        value: z.string(),
      }),
    ),
  })
  .superRefine((data, ctx) => {
    const seen = new Set<string>()
    data.vars.forEach((v, index) => {
      const key = v.key.trim()
      const problem = envKeyProblem(key)
      if (problem) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t(`formChecks:${problem}`),
          path: ['vars', index, 'key'],
        })
      }
      if (key && seen.has(key)) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('formChecks:duplicateKey'),
          path: ['vars', index, 'key'],
        })
      }
      seen.add(key)
    })
  })

type EnvFormValues = z.infer<typeof envSchema>

// Common keys offered as one-click rows; only the key is filled, never a value.
const QUICK_ADD_KEYS = ['NODE_ENV', 'PORT', 'DATABASE_URL']

function toFieldValues(
  env?: Record<string, string>,
): { key: string; value: string }[] {
  return Object.entries(env ?? {}).map(([key, value]) => ({ key, value }))
}

// SharedEnvVarOption is one project/organization/environment shared env
// var this app can reference, offered by EnvEditor's own "Reference
// shared variable" picker below. Value is present only for a non-secret
// var (a secret one's value is never sent to the browser, see
// internal/api/shared_env_secrets.go's sharedEnvVarResource).
export interface SharedEnvVarOption {
  key: string
  tier: 'organization' | 'project' | 'environment'
  secret: boolean
  value?: string
}

export interface EnvVarsFormProps {
  title: string
  description: React.ReactNode
  emptyMessage: string
  pastePlaceholder: string
  values?: Record<string, string>
  isPending: boolean
  errorMessage?: string
  // Call onSaved once the save succeeds so the form re-baselines and the unsaved guard re-arms.
  onSave: (vars: Record<string, string>, onSaved: () => void) => void
  onDirtyChange?: (dirty: boolean) => void
  // Renders next to a row's key input, keyed off that row's live (not
  // just initial) key value: EnvEditor uses this to show which shared
  // tier, if any, an effective value would fall back to.
  renderKeyBadge?: (key: string) => React.ReactNode
  // Read-only rows for keys the effective env resolves from a shared
  // tier that this editor's own values map doesn't set, so they're
  // visible without being part of the editable/save-able field array.
  inheritedRows?: { key: string; value: string; badge: React.ReactNode }[]
  // Shared vars visible to this app (its project's, its project's
  // organization's, and its environment's), offered as a pick-to-
  // override shortcut next to "Add variable": every one of them is
  // already part of this app's effective env automatically, with no
  // action needed here (internal/reconcile/application's resolveEnv),
  // so this exists purely so a user overriding one for just this app
  // doesn't have to retype its key name from memory.
  availableSharedVars?: SharedEnvVarOption[]
  // When exportFilename is set an Export .env button is shown; keys in
  // exportSecretKeys are exported empty, never with a value.
  exportFilename?: string
  exportSecretKeys?: string[]
  // Drops the card chrome and heading when the caller supplies its own.
  bare?: boolean
}

// Wraps a single row's key badge in its own component so only that
// row re-renders on keystroke, via useWatch scoped to one field path.
function EnvRowBadge({
  control,
  index,
  renderKeyBadge,
}: {
  control: Control<EnvFormValues>
  index: number
  renderKeyBadge: (key: string) => React.ReactNode
}) {
  const key = useWatch({ control, name: `vars.${index}.key` })
  return <>{renderKeyBadge(key)}</>
}

// Shared add/remove-list, paste-.env-import, full-replace-save form,
// used by both EnvEditor (an app's own env) and OrganizationEnvEditor
// (an organization's shared env): identical interaction shape, only the
// data source, copy, and save mutation differ per caller. renderKeyBadge
// and inheritedRows are optional and only used by EnvEditor, to show
// shared-tier provenance inline.
export function EnvVarsForm({
  title,
  description,
  emptyMessage,
  pastePlaceholder,
  values,
  isPending,
  errorMessage,
  onSave,
  onDirtyChange,
  renderKeyBadge,
  inheritedRows,
  availableSharedVars,
  exportFilename,
  exportSecretKeys,
  bare = false,
}: EnvVarsFormProps) {
  // Memoized on the values prop itself, not recreated on every render:
  // react-hook-form's own values-sync effect re-runs whenever this object's
  // reference changes, and an unmemoized new-object-every-render here
  // caused it to re-apply on every unrelated state change (e.g. closing
  // the paste dialog right after a staged import), duplicating rows an
  // append() had just added.
  const syncedValues = useMemo(
    () => ({ vars: toFieldValues(values) }),
    [values],
  )
  // formChecks is read by the schema through i18n.t, which never loads a namespace itself.
  const { t: tc } = useTranslation(['common', 'formChecks'])
  const tEnv = useUntypedNamespaceT('envEditor')
  const form = useAppForm<EnvFormValues>(envSchema, {
    values: syncedValues,
    resetOptions: { keepDirtyValues: true },
  })
  const {
    control,
    register,
    handleSubmit,
    formState,
    getValues,
    setValue,
    reset,
  } = form
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  useEffect(() => {
    onDirtyChange?.(formState.isDirty)
  }, [formState.isDirty, onDirtyChange])
  const watchedVars = useWatch({ control, name: 'vars' })
  const { fields, append, remove, replace, update, insert } = useFieldArray({
    control,
    name: 'vars',
  })

  const summaryFields = Object.fromEntries(
    fields.flatMap((_, index) => [
      [
        `vars.${index}.key`,
        { label: tc('formErrorSummary.envKey', { row: index + 1 }) },
      ],
      [
        `vars.${index}.value`,
        { label: tc('formErrorSummary.envValue', { row: index + 1 }) },
      ],
    ]),
  )

  const presentKeys = new Set(watchedVars.map((v) => v.key.trim()))
  const quickKeys = QUICK_ADD_KEYS.filter((k) => !presentKeys.has(k))

  // Only hides rows: save still covers every variable.
  const [filter, setFilter] = useState('')
  const canFilter = fields.length > FILTER_AFTER
  const needle = canFilter ? filter.trim().toLowerCase() : ''
  // Matches the stored name, so a row never vanishes while being renamed.
  const shows = (key: string) =>
    key === '' || key.toLowerCase().includes(needle)

  const isDemo = useIsDemo()
  const [sampleDiff, setSampleDiff] = useState<DemoEnvDiff | null>(null)
  const onSubmit = handleSubmit(
    (formValues) => {
      const vars: Record<string, string> = {}
      for (const v of formValues.vars) {
        vars[v.key.trim()] = v.value
      }
      if (isDemo) {
        setSampleDiff(diffEnvKeys(values ?? {}, vars))
        return
      }
      // Re-baseline on what was typed (secrets stay as entered), so isDirty is false until the next edit.
      onSave(vars, () => {
        reset({ vars: formValues.vars })
      })
    },
    () => setFilter(''),
  )

  // Shared by paste-import and file-import: stages parsed rows into the
  // same useFieldArray as manual entry so the existing "Save variables"
  // click and duplicate-key validation are the only path to a real save.
  //
  // A parsed key that matches an existing row (from a prior manual entry,
  // an earlier paste, or an earlier file import) overwrites that row's
  // value in place instead of being appended as a second row for the
  // duplicate-key validation to flag, matching how re-importing an
  // updated .env block should behave. The same last-one-wins rule also
  // resolves duplicate keys within the parsed block itself, matching real
  // .env semantics.
  const stageParsedEntries = (parsed: { key: string; value: string }[]) => {
    if (parsed.length === 0) return
    setFilter('')
    const currentVars = getValues('vars')
    for (const entry of parsed) {
      const existingIndex = currentVars.findIndex((v) => v.key === entry.key)
      if (existingIndex === -1) {
        currentVars.push(entry)
      } else {
        currentVars[existingIndex] = entry
      }
    }
    replace(currentVars)
  }

  // Picking a shared var appends (or, if already present, updates) a
  // row for it: a secret's value is always left blank (never sent to
  // the browser to prefill), a plain var's current value is prefilled
  // so overriding it here is a one-click edit rather than a retype.
  const handlePickSharedVar = (key: string | null) => {
    const option = availableSharedVars?.find((v) => v.key === key)
    if (!option) {
      return
    }
    setFilter('')
    const newRow = {
      key: option.key,
      value: option.secret ? '' : (option.value ?? ''),
    }
    const currentVars = getValues('vars')
    const existingIndex = currentVars.findIndex((v) => v.key === option.key)
    if (existingIndex === -1) {
      append(newRow)
    } else {
      update(existingIndex, newRow)
    }
  }

  return (
    <Card
      className={
        bare ? 'gap-0 bg-transparent py-0 shadow-none ring-0' : undefined
      }
    >
      {unsavedGuard}
      {bare ? null : (
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <BracesGlassIcon className="size-5" />
            {title}
          </CardTitle>
          <CardDescription>{description}</CardDescription>
        </CardHeader>
      )}
      <CardContent className={bare ? 'px-0' : undefined}>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-3"
        >
          <FormErrorSummary form={form} fields={summaryFields} />
          {canFilter ? (
            <Input
              type="search"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              aria-label={tEnv('filter.label')}
              placeholder={tEnv('filter.label')}
              className="h-8 w-48 font-mono max-sm:h-10 max-sm:w-full"
            />
          ) : null}
          {needle && !fields.some((field) => shows(field.key)) ? (
            <p role="status" className="text-sm text-muted-foreground">
              {tEnv('filter.none', { query: filter.trim() })}
            </p>
          ) : null}
          {fields.length === 0 ? (
            <p className="text-sm text-muted-foreground">{emptyMessage}</p>
          ) : (
            <FieldGroup className="gap-2">
              {fields.map((field, index) => (
                <Field
                  key={field.id}
                  orientation="responsive"
                  className={shows(field.key) ? undefined : 'hidden'}
                >
                  <div className="flex-1">
                    <Input
                      {...register(`vars.${index}.key`)}
                      className="font-mono"
                      placeholder="KEY"
                      aria-label={tEnv('form.variableName')}
                      onPaste={(e) => {
                        const entries = pastedEnv(
                          e.clipboardData.getData('text'),
                        )
                        if (!entries) return
                        e.preventDefault()
                        // The blank row that received the paste is replaced.
                        const row = getValues(`vars.${index}`)
                        if (!row.key && !row.value) remove(index)
                        stageParsedEntries(entries)
                      }}
                    />
                    <FieldError
                      errors={
                        formState.errors.vars?.[index]?.key
                          ? [formState.errors.vars[index]?.key]
                          : undefined
                      }
                    />
                    {renderKeyBadge ? (
                      <div className="mt-1">
                        <EnvRowBadge
                          control={control}
                          index={index}
                          renderKeyBadge={renderKeyBadge}
                        />
                      </div>
                    ) : null}
                  </div>
                  <div className="flex-1">
                    <div className="flex items-start gap-2">
                      <Input
                        {...register(`vars.${index}.value`)}
                        className="flex-1 font-mono"
                        placeholder={tEnv('form.valuePlaceholder')}
                        aria-label={tEnv('form.variableValue')}
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => {
                          const removed = getValues(`vars.${index}`)
                          remove(index)
                          toastUndo({
                            title: tc('undo.envRemoved'),
                            undoLabel: tc('undo.action'),
                            // The row is only form state until saved, so undo re-inserts it.
                            onCommit: () => undefined,
                            onUndo: () => insert(index, removed),
                          })
                        }}
                      >
                        <XGlassIcon size="1.4em" />
                        <span className="sr-only">
                          {tEnv('form.removeVariable')}
                        </span>
                      </Button>
                    </div>
                    <EnvValueWarning
                      envKey={watchedVars[index]?.key ?? ''}
                      value={watchedVars[index]?.value ?? ''}
                      onClean={(next) => {
                        setValue(`vars.${index}.value`, next, {
                          shouldDirty: true,
                        })
                      }}
                    />
                  </div>
                </Field>
              ))}
            </FieldGroup>
          )}
          {inheritedRows && inheritedRows.length > 0 ? (
            <div className="space-y-2 rounded-md border border-dashed border-border p-3">
              <p className="text-xs font-medium text-muted-foreground">
                {tEnv('form.inherited')}
              </p>
              <div className="space-y-1.5">
                {inheritedRows.map((row) => (
                  <div
                    key={row.key}
                    className="flex flex-wrap items-center gap-2 text-sm"
                  >
                    <span className="font-mono text-foreground">{row.key}</span>
                    <TruncatedText
                      as="span"
                      text={row.value}
                      className="max-w-[16rem] truncate font-mono text-muted-foreground"
                    />
                    {row.badge}
                  </div>
                ))}
              </div>
            </div>
          ) : null}
          <EnvPendingDiff saved={values ?? {}} vars={watchedVars} />
          {quickKeys.length > 0 ? (
            <div
              role="group"
              aria-label={tEnv('quickAdd.label')}
              className="flex flex-wrap items-center gap-1.5"
            >
              <span className="text-xs text-muted-foreground">
                {tEnv('quickAdd.label')}
              </span>
              {quickKeys.map((key) => (
                <Button
                  key={key}
                  type="button"
                  variant="outline"
                  size="xs"
                  className="font-mono"
                  aria-label={tEnv('quickAdd.chip', { key })}
                  onClick={() => {
                    setFilter('')
                    append({ key, value: '' })
                  }}
                >
                  {key}
                </Button>
              ))}
            </div>
          ) : null}
          <div className="flex flex-wrap items-center gap-2 pt-1">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setFilter('')
                append({ key: '', value: '' })
              }}
            >
              <PlusGlassIcon size="1.4em" />
              {tEnv('form.addVariable')}
            </Button>
            {availableSharedVars && availableSharedVars.length > 0 ? (
              <Select value="" onValueChange={handlePickSharedVar}>
                <SelectTrigger
                  id="shared-env-var-picker"
                  size="sm"
                  className="w-auto"
                  aria-label={tEnv('form.sharedAria')}
                >
                  <SelectValue placeholder={tEnv('form.sharedPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {availableSharedVars.map((v) => (
                    <SelectItem key={v.key} value={v.key}>
                      <span className="font-mono">{v.key}</span>
                      <span className="ml-2 text-xs text-muted-foreground">
                        {tEnv(`scope.tiers.${v.tier}`)}
                        {v.secret ? tEnv('form.sharedSecret') : ''}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
            <EnvPasteDialog
              placeholder={pastePlaceholder}
              getCurrent={() => {
                const current: Record<string, string> = {}
                for (const v of getValues('vars')) current[v.key] = v.value
                return current
              }}
              onApply={stageParsedEntries}
            />
            {exportFilename ? (
              <EnvExportButton
                env={values ?? {}}
                secretKeys={exportSecretKeys ?? []}
                filename={exportFilename}
              />
            ) : null}
            <Button type="submit" size="sm" disabled={isPending}>
              {isPending ? tEnv('overrideForm.saving') : tEnv('form.save')}
            </Button>
          </div>
          {sampleDiff ? <DemoSampleEnvSaved diff={sampleDiff} /> : null}
          {errorMessage ? (
            <Alert variant="destructive">
              <AlertDescription>{errorMessage}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}
