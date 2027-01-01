import { useId, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { PlayGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import {
  EMPTY_IMAGE_JOB_FORM,
  MIN_SECRET_LENGTH,
  toImageJobInput,
  variableProblem,
  type ImageJobForm,
  type VariableRow,
} from './imageJobForm'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { SecretInput } from '@/components/ui/secret-input'
import { TryInSandbox } from '@/components/sandboxEntry/TryInSandbox'
import { useEnvironmentListOptional } from '@/queries/environments'
import { useStartImageJob, type ImageJob } from '@/queries/imageJobs'
import { useRegistryCredentialsOptional } from '@/queries/registryCredentials'

function VariableFields({
  row,
  rows,
  onChange,
  onRemove,
}: {
  row: VariableRow
  rows: VariableRow[]
  onChange: (next: VariableRow) => void
  onRemove: () => void
}) {
  const { t } = useTranslation('schedules')
  const id = useId()
  const problem = variableProblem(row, rows)
  const ValueInput = row.secret ? SecretInput : Input
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
        <Input
          aria-label={t('imageJobs.form.variableName')}
          aria-invalid={problem !== null}
          aria-describedby={problem ? `${id}-problem` : undefined}
          value={row.name}
          onChange={(e) => onChange({ ...row, name: e.target.value })}
          placeholder="API_URL"
          className="font-mono sm:w-48"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
        />
        <div className="min-w-0 flex-1">
          <ValueInput
            aria-label={t('imageJobs.form.variableValue')}
            value={row.value}
            onChange={(e) => onChange({ ...row, value: e.target.value })}
            className="font-mono"
            autoComplete="off"
          />
        </div>
        <label className="flex items-center gap-1.5 text-sm">
          <Checkbox
            checked={row.secret}
            onCheckedChange={(checked) =>
              onChange({ ...row, secret: checked === true })
            }
          />
          {t('imageJobs.form.secret')}
        </label>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={onRemove}
          aria-label={t('imageJobs.form.removeVariable', {
            name: row.name || t('imageJobs.form.variableName'),
          })}
        >
          <XGlassIcon className="size-5" />
        </Button>
      </div>
      {problem ? (
        <p id={`${id}-problem`} className="text-xs text-destructive">
          {t(`imageJobs.form.problem.${problem}`, { min: MIN_SECRET_LENGTH })}
        </p>
      ) : null}
    </li>
  )
}

export function RunImageModal({
  projectId,
  projectName,
  initial,
  onClose,
  onStarted,
}: {
  projectId: string
  projectName: string
  initial?: ImageJobForm
  onClose: () => void
  onStarted: (job: ImageJob) => void
}) {
  const { t } = useTranslation('schedules')
  const id = useId()
  const nextRow = useRef(0)
  const [form, setForm] = useState<ImageJobForm>(
    initial ?? EMPTY_IMAGE_JOB_FORM,
  )
  const environments = useEnvironmentListOptional(projectId)
  const credentials = useRegistryCredentialsOptional()
  const start = useStartImageJob(projectId)
  const set = (patch: Partial<ImageJobForm>) =>
    setForm((prev) => ({ ...prev, ...patch }))
  const ready =
    form.image.trim() !== '' &&
    form.variables.every((v) => variableProblem(v, form.variables) === null)

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready || start.isPending) return
    start.mutate(toImageJobInput(form), { onSuccess: onStarted })
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      focusBody
      title={t('imageJobs.form.title')}
      subtitle={t('imageJobs.form.subtitle', { project: projectName })}
    >
      <form onSubmit={onSubmit} className="space-y-4">
        {initial ? (
          <p className="text-sm text-muted-foreground">
            {t('imageJobs.form.rerunHint')}
          </p>
        ) : null}
        <Field>
          <FieldLabel htmlFor={`${id}-image`}>
            {t('imageJobs.form.image')}
          </FieldLabel>
          <Input
            id={`${id}-image`}
            value={form.image}
            onChange={(e) => set({ image: e.target.value })}
            placeholder="alpine:3" // i18n-ignore
            className="font-mono"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            required
          />
          <TryInSandbox image={form.image.trim()} />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-command`}>
            {t('imageJobs.form.command')}
          </FieldLabel>
          <Input
            id={`${id}-command`}
            value={form.command}
            onChange={(e) => set({ command: e.target.value })}
            className="font-mono"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            aria-describedby={`${id}-command-hint`}
          />
          <p
            id={`${id}-command-hint`}
            className="text-xs text-muted-foreground"
          >
            {t('imageJobs.form.commandHint')}
          </p>
        </Field>

        <div className="grid gap-4 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${id}-environment`}>
              {t('imageJobs.form.environment')}
            </FieldLabel>
            <NativeSelect
              id={`${id}-environment`}
              value={form.environmentId}
              onChange={(e) => set({ environmentId: e.target.value })}
            >
              <option value="">{t('imageJobs.form.defaultEnvironment')}</option>
              {(environments.data ?? []).map((env) => (
                <option key={env.id} value={env.id} disabled={env.protected}>
                  {env.protected
                    ? t('imageJobs.form.protectedEnvironment', {
                        name: env.name,
                      })
                    : env.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
          {credentials.data && credentials.data.length > 0 ? (
            <Field>
              <FieldLabel htmlFor={`${id}-credential`}>
                {t('imageJobs.form.credential')}
              </FieldLabel>
              <NativeSelect
                id={`${id}-credential`}
                value={form.credential}
                onChange={(e) => set({ credential: e.target.value })}
              >
                <option value="">{t('imageJobs.form.publicImage')}</option>
                {credentials.data.map((c) => (
                  <option key={c.id} value={c.name}>
                    {c.name}
                  </option>
                ))}
              </NativeSelect>
            </Field>
          ) : null}
        </div>

        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">
            {t('imageJobs.variables')}
          </legend>
          {form.variables.length > 0 ? (
            <ul className="space-y-2">
              {form.variables.map((row) => (
                <VariableFields
                  key={row.id}
                  row={row}
                  rows={form.variables}
                  onChange={(next) =>
                    set({
                      variables: form.variables.map((v) =>
                        v.id === row.id ? next : v,
                      ),
                    })
                  }
                  onRemove={() =>
                    set({
                      variables: form.variables.filter((v) => v.id !== row.id),
                    })
                  }
                />
              ))}
            </ul>
          ) : null}
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              nextRow.current += 1
              set({
                variables: [
                  ...form.variables,
                  { id: nextRow.current, name: '', value: '', secret: false },
                ],
              })
            }}
          >
            <PlusGlassIcon className="size-4" data-icon="inline-start" />
            {t('imageJobs.form.addVariable')}
          </Button>
        </fieldset>

        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">
            {t('imageJobs.limits')}
          </legend>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
            {(
              [
                ['memory', 1, 'numeric'],
                ['cpu', 0.01, 'decimal'],
                ['timeout', 1, 'numeric'],
              ] as const
            ).map(([key, step, mode]) => (
              <Field key={key}>
                <FieldLabel htmlFor={`${id}-${key}`}>
                  {t(`imageJobs.form.${key}`)}
                </FieldLabel>
                <Input
                  id={`${id}-${key}`}
                  type="number"
                  inputMode={mode}
                  min={step}
                  step={step}
                  value={form[key]}
                  onChange={(e) => set({ [key]: e.target.value })}
                  placeholder={t('imageJobs.form.default')}
                />
              </Field>
            ))}
          </div>
        </fieldset>

        {start.error ? (
          <Alert variant="destructive">
            <AlertDescription>{start.error.message}</AlertDescription>
          </Alert>
        ) : null}

        <ModalFooter status={t('imageJobs.form.footer')}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('imageJobs.close')}
          </Button>
          <Button type="submit" disabled={!ready || start.isPending}>
            <PlayGlassIcon className="size-5" data-icon="inline-start" />
            {t(start.isPending ? 'imageJobs.form.starting' : 'imageJobs.run')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: de118bd07a7c
