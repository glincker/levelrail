import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { ActivityGlassIcon } from '@thesvg/ui-react'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import {
  probeSchema,
  toProbe,
  toProbeFieldValues,
} from '../lib/healthProbeForm'
import { probeTimingDefaults } from '../lib/healthCheckDefaults'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { InfoTip } from '@/components/kit'
import { useTranslation } from 'react-i18next'
import { HealthQuickSetup } from './HealthQuickSetup'
import { ProbeFields, type HealthFormValues } from './ProbeFields'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { toast } from '@/components/ui/toast'
import { SaveEffect } from './SaveEffect'

const healthSchema = z.object({
  readiness: probeSchema,
  liveness: probeSchema,
  startup: probeSchema,
})

// Same add/remove-list-free, full-replace-PUT pattern as DomainEditor and
// EnvEditor, bound to AppDetail.health instead. `values` +
// `resetOptions.keepDirtyValues` is preserved for the same reason
// DomainEditor documents: this editor, DomainEditor, EnvEditor, and
// ResourceLimitsEditor all read from and write to the same AppDetail
// object, so a background refetch triggered by one of them must not wipe
// out unsaved edits sitting in this one.
export function HealthCheckEditor({ app }: { app: AppDetail }) {
  const { t: tp } = useTranslation('appPages')
  const { t } = useTranslation('appRows')
  const { t: tr } = useTranslation('resources', { useSuspense: false })
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const {
    control,
    register,
    handleSubmit,
    formState,
    setValue,
    getValues,
    reset,
  } = useForm<HealthFormValues>({
    resolver: zodResolver(healthSchema),
    values: {
      readiness: toProbeFieldValues(app.health?.readiness),
      liveness: toProbeFieldValues(app.health?.liveness),
      startup: toProbeFieldValues(app.health?.startup),
    },
    resetOptions: { keepDirtyValues: true },
  })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  const readinessEnabled = useWatch({ control, name: 'readiness.enabled' })

  // The overwhelmingly common case is the same path for both probes, so
  // one click copies readiness's HTTP/exec settings onto liveness,
  // leaving liveness's own timing alone unless it is still blank.
  function copyReadinessToLiveness() {
    const readiness = getValues('readiness')
    const liveness = getValues('liveness')
    const defaults = probeTimingDefaults('liveness')
    setValue(
      'liveness',
      {
        ...liveness,
        enabled: readiness.enabled,
        useExec: readiness.useExec,
        useTcp: readiness.useTcp,
        path: readiness.path,
        https: readiness.https,
        host: readiness.host,
        headers: readiness.headers,
        tlsSkipVerify: readiness.tlsSkipVerify,
        followRedirects: readiness.followRedirects,
        expectedStatus: readiness.expectedStatus,
        execCommand: readiness.execCommand,
        port: readiness.port,
        intervalSeconds: liveness.intervalSeconds || defaults.intervalSeconds,
        timeoutSeconds: liveness.timeoutSeconds || defaults.timeoutSeconds,
        failures: liveness.failures || defaults.failures,
      },
      { shouldDirty: true, shouldValidate: true },
    )
  }

  const onSubmit = handleSubmit((values) => {
    const submitted = getValues()
    updateApp.mutate(
      {
        name: app.name,
        health: {
          ...app.health,
          readiness: toProbe(values.readiness, app.health?.readiness),
          liveness: toProbe(values.liveness, app.health?.liveness),
          startup: toProbe(values.startup, app.health?.startup),
        },
      },
      {
        onSuccess: () => {
          reset(submitted)
          // The control plane reads probes on every pass, so no restart.
          toast.add({
            title: t('healthEditor.saved'),
            description: tr('health.savedLive'),
            type: 'success',
          })
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ActivityGlassIcon className="size-5" />
          {t('healthEditor.title')}
          <InfoTip
            helpPath="/app-spec-reference#health-checks"
            helpLabel={tp('health.reference')}
          >
            {tp('health.probesTip')}
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <HealthQuickSetup
            key={app.name}
            appName={app.name}
            control={control}
            setValue={setValue}
          />
          <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-2 xl:grid-cols-3">
            <ProbeFields
              key={`${app.name}-readiness`}
              title={t('healthEditor.readinessProbe')}
              fieldPrefix="readiness"
              control={control}
              register={register}
              setValue={setValue}
              formState={formState}
              currentProbe={app.health?.readiness}
              appName={app.name}
            />
            <ProbeFields
              key={`${app.name}-liveness`}
              title={t('healthEditor.livenessProbe')}
              fieldPrefix="liveness"
              control={control}
              register={register}
              setValue={setValue}
              formState={formState}
              currentProbe={app.health?.liveness}
              appName={app.name}
              headerAction={
                <Button
                  type="button"
                  size="xs"
                  variant="outline"
                  disabled={!readinessEnabled}
                  onClick={copyReadinessToLiveness}
                >
                  {t('healthEditor.sameAsReadiness')}
                </Button>
              }
            />
            <ProbeFields
              key={`${app.name}-startup`}
              title={t('healthEditor.startupProbe')}
              fieldPrefix="startup"
              control={control}
              register={register}
              setValue={setValue}
              formState={formState}
              currentProbe={app.health?.startup}
              appName={app.name}
            />
          </div>
          <SaveEffect setting="appHealth" dirty={formState.isDirty} />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending
                ? t('healthEditor.saving')
                : t('healthEditor.save')}
            </Button>
          </div>
          {updateApp.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{updateApp.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}
