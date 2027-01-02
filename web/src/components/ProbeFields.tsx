import { useState } from 'react'
import {
  Controller,
  useWatch,
  type Control,
  type FormState,
  type UseFormRegister,
  type UseFormSetValue,
} from 'react-hook-form'
import type { ReactNode } from 'react'
import type { ServiceProbe } from '../types/appDetail'
import type { ProbeFormValues } from '../lib/healthProbeForm'
import { execToCommand } from '../lib/healthProbeForm'
import { useTranslation } from 'react-i18next'
import { presetTiming, probeTimingDefaults } from '../lib/healthCheckDefaults'
import { useHealthPresets, type HealthPreset } from '../queries/healthPresets'
import { formatDurationNs } from '../lib/format'
import { HealthCheckAutoDetect } from './HealthCheckAutoDetect'
import { ProbeHeaderFields } from './ProbeHeaderFields'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

export interface HealthFormValues {
  readiness: ProbeFormValues
  liveness: ProbeFormValues
  startup: ProbeFormValues
}

type Prefix = 'readiness' | 'liveness' | 'startup'
type BoolField =
  | 'enabled'
  | 'useExec'
  | 'useTcp'
  | 'https'
  | 'tlsSkipVerify'
  | 'followRedirects'

interface ProbeFieldsProps {
  title: string
  fieldPrefix: Prefix
  control: Control<HealthFormValues>
  register: UseFormRegister<HealthFormValues>
  setValue: UseFormSetValue<HealthFormValues>
  formState: FormState<HealthFormValues>
  currentProbe?: ServiceProbe | null
  headerAction?: ReactNode
  // Name of the app this probe belongs to, needed only to call the
  // auto-detect endpoint; omit to hide that button entirely (e.g. a
  // creation form with no running container to probe yet).
  appName?: string
}

function ToggleField({
  control,
  fieldPrefix,
  name,
  label,
  description,
  disabled,
}: {
  control: Control<HealthFormValues>
  fieldPrefix: Prefix
  name: BoolField
  label: string
  description?: string
  disabled?: boolean
}) {
  const id = `${fieldPrefix}-${name}`
  return (
    <Field orientation="horizontal">
      <Controller
        control={control}
        name={`${fieldPrefix}.${name}`}
        render={({ field }) => (
          <Switch
            id={id}
            checked={field.value}
            onCheckedChange={field.onChange}
            disabled={disabled}
          />
        )}
      />
      <div>
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        {description ? (
          <FieldDescription>{description}</FieldDescription>
        ) : null}
      </div>
    </Field>
  )
}

function isCustomPath(path: string, presets: HealthPreset[]): boolean {
  return (
    presets.length > 0 && path !== '' && !presets.some((p) => p.path === path)
  )
}

// Shown in the empty timing inputs and on the closed Advanced button.
const TIMING_PLACEHOLDER = { interval: '5', timeout: '2', failures: '3' }

// Buttons shown before the "more" disclosure; the rest of the catalog stays one click away.
const PRESETS_SHOWN = 5

export function ProbeFields({
  title,
  fieldPrefix,
  control,
  register,
  setValue,
  formState,
  currentProbe,
  headerAction,
  appName,
}: ProbeFieldsProps) {
  const errors = formState.errors[fieldPrefix]
  const value = useWatch({ control, name: fieldPrefix })
  // Caller passes key={app.name} so this remounts (and re-derives this
  // local UI-only choice) when the editor is reused for a different app.
  const { t: tp } = useTranslation('appPages')
  const { t: td } = useTranslation('deploys')
  const catalog = useHealthPresets()
  const presets = catalog?.presets ?? []
  const [showAllPresets, setShowAllPresets] = useState(false)
  const [pickedCustom, setPickedCustom] = useState(false)
  // A startup probe is tuned like liveness: slow, patient defaults.
  const timingKind = fieldPrefix === 'readiness' ? 'readiness' : 'liveness'

  const describe = (probe: ServiceProbe) => {
    if (probe.tcp) {
      return probe.port
        ? td('probeForm.tcpSummaryPort', { port: probe.port })
        : td('probeForm.tcpSummary')
    }
    if (probe.exec?.length) return `exec ${execToCommand(probe.exec)}`
    return td(
      probe.port ? 'probeForm.httpSummaryPort' : 'probeForm.httpSummary',
      {
        port: probe.port,
        scheme: (probe.scheme ?? 'http').toUpperCase(),
        path: probe.path,
        status: probe.expected_status ?? '200-299',
        interpolation: { escapeValue: false },
      },
    )
  }
  const currentSummary = currentProbe
    ? td('probeForm.currently', {
        probe: describe(currentProbe),
        interval: formatDurationNs(currentProbe.interval),
        interpolation: { escapeValue: false },
      })
    : td('probeForm.notConfigured')

  function applyPreset(path: string) {
    setPickedCustom(false)
    const defaults = presetTiming(catalog?.[timingKind], timingKind)
    setValue(`${fieldPrefix}.useExec`, false, { shouldDirty: true })
    setValue(`${fieldPrefix}.useTcp`, false, { shouldDirty: true })
    setValue(`${fieldPrefix}.path`, path, {
      shouldDirty: true,
      shouldValidate: true,
    })
    setValue(`${fieldPrefix}.intervalSeconds`, defaults.intervalSeconds, {
      shouldDirty: true,
    })
    setValue(`${fieldPrefix}.timeoutSeconds`, defaults.timeoutSeconds, {
      shouldDirty: true,
    })
    setValue(`${fieldPrefix}.failures`, defaults.failures, {
      shouldDirty: true,
    })
  }

  function useCustomPath() {
    setPickedCustom(true)
    setValue(`${fieldPrefix}.useExec`, false, { shouldDirty: true })
    setValue(`${fieldPrefix}.useTcp`, false, { shouldDirty: true })
    const defaults = probeTimingDefaults(timingKind)
    if (value.intervalSeconds === '') {
      setValue(`${fieldPrefix}.intervalSeconds`, defaults.intervalSeconds, {
        shouldDirty: true,
      })
    }
    if (value.timeoutSeconds === '' && defaults.timeoutSeconds !== '') {
      setValue(`${fieldPrefix}.timeoutSeconds`, defaults.timeoutSeconds, {
        shouldDirty: true,
      })
    }
    if (value.failures === '' && defaults.failures !== '') {
      setValue(`${fieldPrefix}.failures`, defaults.failures, {
        shouldDirty: true,
      })
    }
  }

  function disableProbe() {
    setValue(`${fieldPrefix}.enabled`, false, { shouldDirty: true })
  }

  const activePresetId = presets.find((p) => p.path === value.path)?.id
  const customPath = pickedCustom || isCustomPath(value.path, presets)
  const visiblePresets = showAllPresets
    ? presets
    : presets.slice(0, PRESETS_SHOWN)

  return (
    <div className="rounded-md border border-border p-3">
      <div className="flex items-center justify-between gap-2">
        <ToggleField
          control={control}
          fieldPrefix={fieldPrefix}
          name="enabled"
          label={title}
        />
        {headerAction}
      </div>
      <FieldDescription className="mt-1">{currentSummary}</FieldDescription>

      {value.enabled ? (
        <FieldGroup className="mt-3 gap-2">
          {value.useTcp ? null : (
            <ToggleField
              control={control}
              fieldPrefix={fieldPrefix}
              name="useExec"
              label={td('probeForm.execToggle')}
              description={td('probeForm.execToggleHelp')}
            />
          )}
          {value.useExec ? null : (
            <ToggleField
              control={control}
              fieldPrefix={fieldPrefix}
              name="useTcp"
              label={td('probeForm.tcpToggle')}
              description={td('probeForm.tcpToggleHelp')}
            />
          )}
          {value.useTcp ? null : value.useExec ? (
            <Field>
              <FieldLabel htmlFor={`${fieldPrefix}-exec`}>
                {td('probeForm.command')}
              </FieldLabel>
              <Input
                id={`${fieldPrefix}-exec`}
                {...register(`${fieldPrefix}.execCommand`)}
                className="font-mono"
                placeholder="pg_isready -U app"
              />
              <FieldDescription>{td('probeForm.commandHelp')}</FieldDescription>
              <FieldError errors={[errors?.execCommand]} />
            </Field>
          ) : (
            <>
              <Field>
                <FieldLabel>{td('probeForm.healthPath')}</FieldLabel>
                <div
                  className="flex flex-wrap gap-1.5"
                  role="group"
                  aria-label={td('probeForm.presetGroup', { title })}
                >
                  {visiblePresets.map((preset) => (
                    <Button
                      key={preset.id}
                      type="button"
                      size="xs"
                      variant={
                        activePresetId === preset.id ? 'secondary' : 'outline'
                      }
                      title={preset.hint}
                      onClick={() => applyPreset(preset.path)}
                    >
                      {preset.path}
                    </Button>
                  ))}
                  {presets.length > PRESETS_SHOWN ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      aria-expanded={showAllPresets}
                      onClick={() => setShowAllPresets((v) => !v)}
                    >
                      {showAllPresets
                        ? tp('health.fewerPresets')
                        : tp('health.morePresets')}
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    size="xs"
                    variant={customPath ? 'secondary' : 'outline'}
                    onClick={useCustomPath}
                  >
                    {td('probeForm.customPath')}
                  </Button>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={disableProbe}
                  >
                    {td('probeForm.noCheck')}
                  </Button>
                </div>
                <FieldDescription>
                  {td('probeForm.presetHelp')}
                </FieldDescription>
              </Field>
              {appName ? (
                <HealthCheckAutoDetect
                  appName={appName}
                  onUsePath={(path) => applyPreset(path)}
                />
              ) : null}
              {customPath ? (
                <Field>
                  <FieldLabel htmlFor={`${fieldPrefix}-path`}>
                    {td('probeForm.path')}
                  </FieldLabel>
                  <Input
                    id={`${fieldPrefix}-path`}
                    {...register(`${fieldPrefix}.path`)}
                    className="font-mono"
                    placeholder="/healthz"
                  />
                  <FieldError errors={[errors?.path]} />
                </Field>
              ) : null}
            </>
          )}
          <AdvancedFields
            fieldPrefix={fieldPrefix}
            control={control}
            register={register}
            formState={formState}
            useExec={value.useExec || value.useTcp}
            showPort={!value.useExec}
            https={value.https}
            timing={value}
          />
        </FieldGroup>
      ) : (
        <p className="mt-3 text-sm text-muted-foreground">
          {td('probeForm.probeOff')}
        </p>
      )}
    </div>
  )
}

function AdvancedFields({
  fieldPrefix,
  control,
  register,
  formState,
  useExec,
  showPort,
  https,
  timing,
}: Pick<
  ProbeFieldsProps,
  'fieldPrefix' | 'control' | 'register' | 'formState'
> & {
  useExec: boolean
  showPort: boolean
  https: boolean
  timing: ProbeFormValues
}) {
  const { t: td } = useTranslation('deploys')
  const errors = formState.errors[fieldPrefix]
  return (
    <Collapsible className="space-y-2">
      <CollapsibleTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-auto max-w-full flex-wrap justify-start gap-x-2 py-1.5 text-left whitespace-normal"
          />
        }
      >
        <span>{td('probeForm.advanced')}</span>
        <span className="font-normal text-muted-foreground">
          {[
            `${td('probeForm.interval')}: ${timing.intervalSeconds || TIMING_PLACEHOLDER.interval}`,
            `${td('probeForm.timeout')}: ${timing.timeoutSeconds || TIMING_PLACEHOLDER.timeout}`,
            `${td('probeForm.failures')}: ${timing.failures || TIMING_PLACEHOLDER.failures}`,
          ].join(', ')}
        </span>
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <FieldGroup className="gap-2 rounded-md border border-border/60 p-2.5">
          {showPort ? (
            <Field>
              <FieldLabel htmlFor={`${fieldPrefix}-port`}>
                {td('probeForm.port')}
              </FieldLabel>
              <Input
                id={`${fieldPrefix}-port`}
                {...register(`${fieldPrefix}.port`)}
                inputMode="numeric"
              />
              <FieldDescription>{td('probeForm.portHelp')}</FieldDescription>
              <FieldError errors={[errors?.port]} />
            </Field>
          ) : null}
          {!useExec ? (
            <>
              <ToggleField
                control={control}
                fieldPrefix={fieldPrefix}
                name="https"
                label={td('probeForm.https')}
              />
              <ToggleField
                control={control}
                fieldPrefix={fieldPrefix}
                name="tlsSkipVerify"
                label={td('probeForm.skipTls')}
                description={td('probeForm.skipTlsHelp')}
                disabled={!https}
              />
              <FieldError errors={[errors?.tlsSkipVerify]} />
              <ToggleField
                control={control}
                fieldPrefix={fieldPrefix}
                name="followRedirects"
                label={td('probeForm.followRedirects')}
                description={td('probeForm.followRedirectsHelp')}
              />
              <Field>
                <FieldLabel htmlFor={`${fieldPrefix}-expected-status`}>
                  {td('probeForm.expectedStatus')}
                </FieldLabel>
                <Input
                  id={`${fieldPrefix}-expected-status`}
                  {...register(`${fieldPrefix}.expectedStatus`)}
                  className="font-mono"
                  placeholder="200-299"
                />
                <FieldDescription>
                  {td('probeForm.expectedStatusHelp')}
                </FieldDescription>
                <FieldError errors={[errors?.expectedStatus]} />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${fieldPrefix}-host`}>
                  {td('probeForm.hostHeader')}
                </FieldLabel>
                <Input
                  id={`${fieldPrefix}-host`}
                  {...register(`${fieldPrefix}.host`)}
                  className="font-mono"
                  placeholder="app.example.com"
                />
                <FieldError errors={[errors?.host]} />
              </Field>
              <ProbeHeaderFields
                fieldPrefix={fieldPrefix}
                control={control}
                register={register}
                formState={formState}
              />
            </>
          ) : null}
          <TimingFields
            fieldPrefix={fieldPrefix}
            register={register}
            formState={formState}
          />
        </FieldGroup>
      </CollapsiblePanel>
    </Collapsible>
  )
}

function TimingFields({
  fieldPrefix,
  register,
  formState,
}: Pick<ProbeFieldsProps, 'fieldPrefix' | 'register' | 'formState'>) {
  const { t: td } = useTranslation('deploys')
  const errors = formState.errors[fieldPrefix]
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${fieldPrefix}-interval`}>
          {td('probeForm.interval')}
        </FieldLabel>
        <Input
          id={`${fieldPrefix}-interval`}
          {...register(`${fieldPrefix}.intervalSeconds`)}
          inputMode="decimal"
          placeholder={TIMING_PLACEHOLDER.interval}
        />
        <FieldError errors={[errors?.intervalSeconds]} />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${fieldPrefix}-timeout`}>
          {td('probeForm.timeout')}
        </FieldLabel>
        <Input
          id={`${fieldPrefix}-timeout`}
          {...register(`${fieldPrefix}.timeoutSeconds`)}
          inputMode="decimal"
          placeholder={TIMING_PLACEHOLDER.timeout}
        />
        <FieldError errors={[errors?.timeoutSeconds]} />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${fieldPrefix}-failures`}>
          {td('probeForm.failures')}
        </FieldLabel>
        <Input
          id={`${fieldPrefix}-failures`}
          {...register(`${fieldPrefix}.failures`)}
          inputMode="numeric"
          placeholder={TIMING_PLACEHOLDER.failures}
        />
        <FieldError errors={[errors?.failures]} />
      </Field>
    </>
  )
}
