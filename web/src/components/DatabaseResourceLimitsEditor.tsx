import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import i18n from 'i18next'
import { useTranslation } from 'react-i18next'
import { CpuGlassIcon } from '@thesvg/ui-react'
import type {
  DatabaseResource,
  ServiceResources,
} from '../types/databaseDetail'
import { useQuery } from '@tanstack/react-query'
import {
  databaseStatusQueryOptions,
  useSetDatabaseResources,
} from '../queries/databases'
import { CpuWeightNotice } from './CpuWeightNotice'
import { CapacityFitHint } from './CapacityFitHint'
import { formatBytes, formatNanoCpus } from '../lib/format'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { NodeCapacityHint } from './NodeCapacityHint'
import { DatabaseLimitBar } from './LimitBar'
import { ResourceChangeConfirm } from './databases/resources/ResourceChangeConfirm'
import {
  impactKind,
  shrinksBelowPeak,
} from './databases/resources/sizingHelpers'
import { useResourceUsage } from './databases/resources/useResourceUsage'

// Database counterpart to ResourceLimitsEditor.tsx (apps): same schema,
// same lossless-MiB-integer field choice (see that component's own
// top-of-file comment for the float-drift reasoning), same toggle
// layout, same swap/cpuset fields and cross-field validation. The one
// real difference is the submit path: apps go through useUpdateApp's
// general PUT /apps/{name}, databases through the dedicated
// useSetDatabaseResources (PUT /databases/{name}/resources), since
// there is no PUT /databases/{name} to fold this into.
// Docker refuses a smaller memory limit.
const MIN_MEMORY_MIB = 6
const cpusetPattern = /^[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*$/

const resourcesSchema = z
  .object({
    memoryEnabled: z.boolean(),
    memoryMib: z.string().trim(),
    cpuEnabled: z.boolean(),
    cpuCores: z.string().trim(),
    swapEnabled: z.boolean(),
    swapMib: z.string().trim(),
    cpusetEnabled: z.boolean(),
    cpusetValue: z.string().trim(),
  })
  .superRefine((data, ctx) => {
    if (data.memoryEnabled) {
      const n = Number(data.memoryMib)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.positiveMib'),
          path: ['memoryMib'],
        })
      } else if (!Number.isInteger(n)) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.memoryWhole'),
          path: ['memoryMib'],
        })
      } else if (n < MIN_MEMORY_MIB) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('appRows:limits.minMemory'),
          path: ['memoryMib'],
        })
      }
    }
    if (data.cpuEnabled) {
      const n = Number(data.cpuCores)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.positiveCpu'),
          path: ['cpuCores'],
        })
      }
    }
    if (data.swapEnabled) {
      if (!data.memoryEnabled) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.swapNeedsMemory'),
          path: ['swapMib'],
        })
      }
      const n = Number(data.swapMib)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.positiveMib'),
          path: ['swapMib'],
        })
      } else if (!Number.isInteger(n)) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('databases:limitsEditor.swapWhole'),
          path: ['swapMib'],
        })
      } else if (data.memoryEnabled) {
        // Docker's MemorySwap is memory+swap combined, not swap on top
        // of memory, so a value below the memory limit is nonsensical.
        const memoryN = Number(data.memoryMib)
        if (Number.isFinite(memoryN) && n < memoryN) {
          ctx.addIssue({
            code: 'custom',
            message: i18n.t('databases:limitsEditor.swapAtLeast'),
            path: ['swapMib'],
          })
        }
      }
    }
    if (data.cpusetEnabled && !cpusetPattern.test(data.cpusetValue)) {
      ctx.addIssue({
        code: 'custom',
        message: i18n.t('databases:limitsEditor.cpuList'),
        path: ['cpusetValue'],
      })
    }
  })

type ResourcesFormValues = z.infer<typeof resourcesSchema>

function toFieldValues(
  resources?: ServiceResources | null,
): ResourcesFormValues {
  const memoryBytes = resources?.memory_bytes
  const nanoCpus = resources?.nano_cpus
  const swapBytes = resources?.swap_memory_bytes
  const cpusetCpus = resources?.cpuset_cpus
  return {
    memoryEnabled: !!memoryBytes && memoryBytes > 0,
    memoryMib:
      memoryBytes && memoryBytes > 0
        ? String(Math.round(memoryBytes / 1_048_576))
        : '',
    cpuEnabled: !!nanoCpus && nanoCpus > 0,
    cpuCores: nanoCpus && nanoCpus > 0 ? String(nanoCpus / 1_000_000_000) : '',
    swapEnabled: !!swapBytes && swapBytes > 0,
    swapMib:
      swapBytes && swapBytes > 0
        ? String(Math.round(swapBytes / 1_048_576))
        : '',
    cpusetEnabled: !!cpusetCpus,
    cpusetValue: cpusetCpus ?? '',
  }
}

// A limit that is toggled off is sent as 0 rather than omitted, the same
// convention ResourceLimitsEditor.tsx's own toResources documents: this
// endpoint is also a full replace of the resources field (never a
// partial merge), so an explicit 0 is the unambiguous way to clear a
// previously-set limit.
// Stored bytes survive when the MiB field still shows them, so an untouched
// limit set in bytes over the API is not rounded on save.
function toBytes(mib: string, stored?: number): number {
  const n = Math.round(Number(mib))
  return stored && Math.round(stored / 1_048_576) === n ? stored : n * 1_048_576
}

function toResources(
  values: ResourcesFormValues,
  current?: ServiceResources | null,
): ServiceResources {
  return {
    // Fields this form does not edit (GPU, shm, requests, IO) must survive the replace.
    ...current,
    memory_bytes: values.memoryEnabled
      ? toBytes(values.memoryMib, current?.memory_bytes)
      : 0,
    nano_cpus: values.cpuEnabled
      ? Math.round(Number(values.cpuCores) * 1_000_000_000)
      : 0,
    swap_memory_bytes: values.swapEnabled
      ? toBytes(values.swapMib, current?.swap_memory_bytes)
      : 0,
    cpuset_cpus: values.cpusetEnabled ? values.cpusetValue : '',
  }
}

export function DatabaseResourceLimitsEditor({
  database,
}: {
  database: DatabaseResource
}) {
  const { t } = useTranslation('databases')
  const { data: conditions } = useQuery(
    databaseStatusQueryOptions(database.name),
  )
  const setResources = useSetDatabaseResources()
  const { control, register, handleSubmit, formState, setValue } =
    useForm<ResourcesFormValues>({
      resolver: zodResolver(resourcesSchema),
      values: toFieldValues(database.resources),
      resetOptions: { keepDirtyValues: true },
    })
  const [memoryMib, cpuCores] = useWatch({
    control,
    name: ['memoryMib', 'cpuCores'],
  })

  const [pending, setPending] = useState<ServiceResources | null>(null)
  const usage = useResourceUsage(database)

  function apply(resources: ServiceResources) {
    setResources.mutate(
      { name: database.name, resources },
      {
        onSuccess: (updated) => {
          setPending(null)
          // The backend pushes new limits onto a running container live
          // whenever one exists, so only say "will apply later" when it
          // genuinely couldn't.
          toast.add({
            title: updated.resources_applied_live
              ? t('limitsEditor.updated')
              : t('limitsEditor.savedRestart'),
            type: 'success',
          })
        },
      },
    )
  }

  const onSubmit = handleSubmit((values) => {
    setPending(toResources(values, database.resources))
  })

  const before = {
    memoryBytes: database.resources?.memory_bytes ?? 0,
    nanoCpus: database.resources?.nano_cpus ?? 0,
  }
  const after = {
    memoryBytes: pending?.memory_bytes ?? 0,
    nanoCpus: pending?.nano_cpus ?? 0,
  }

  return (
    <Card>
      <ResourceChangeConfirm
        open={pending !== null}
        impact={impactKind(Boolean(database.suspended), before, after)}
        shrinks={shrinksBelowPeak(usage.memPeak, after.memoryBytes)}
        memory={after.memoryBytes}
        cpu={after.nanoCpus}
        pending={setResources.isPending}
        onConfirm={() => {
          if (pending) apply(pending)
        }}
        onCancel={() => {
          setPending(null)
        }}
      />
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <CpuGlassIcon className="size-5" />
          {t('limitsEditor.title')}
        </CardTitle>
        <CardDescription>{t('limitsEditor.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <CpuWeightNotice conditions={conditions} />
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="memoryEnabled"
                  render={({ field }) => (
                    <Switch
                      id="db-memory-enabled"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="db-memory-enabled">
                  {t('limitsEditor.memoryLimit')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {t('limitsEditor.currently', {
                  value: formatBytes(database.resources?.memory_bytes),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="memoryEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="db-memory-mib">
                          {t('limitsEditor.limitMib')}
                        </FieldLabel>
                        <Input
                          id="db-memory-mib"
                          {...register('memoryMib')}
                          inputMode="numeric"
                          placeholder="512"
                        />
                        <FieldError errors={[formState.errors.memoryMib]} />
                        <DatabaseLimitBar
                          databaseName={database.name}
                          nodeId={database.node_id}
                          dimension="memory"
                          value={memoryMib}
                        />
                        <NodeCapacityHint
                          nodeId={database.node_id}
                          dimension="memory"
                        />
                        <CapacityFitHint
                          nodeId={database.node_id}
                          dimension="memory"
                          value={memoryMib}
                          onUseMax={(max) => {
                            setValue('memoryMib', max, { shouldDirty: true })
                          }}
                        />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {t('limitsEditor.noMemory')}
                    </p>
                  )
                }
              />
            </div>

            <div>
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="cpuEnabled"
                  render={({ field }) => (
                    <Switch
                      id="db-cpu-enabled"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="db-cpu-enabled">
                  {t('limitsEditor.cpuLimit')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {t('limitsEditor.currently', {
                  value: formatNanoCpus(database.resources?.nano_cpus),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="cpuEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="db-cpu-cores">
                          {t('limitsEditor.limitCores')}
                        </FieldLabel>
                        <Input
                          id="db-cpu-cores"
                          {...register('cpuCores')}
                          inputMode="decimal"
                          placeholder="0.5"
                        />
                        <FieldError errors={[formState.errors.cpuCores]} />
                        <DatabaseLimitBar
                          databaseName={database.name}
                          nodeId={database.node_id}
                          dimension="cpu"
                          value={cpuCores}
                        />
                        <NodeCapacityHint
                          nodeId={database.node_id}
                          dimension="cpu"
                        />
                        <CapacityFitHint
                          nodeId={database.node_id}
                          dimension="cpu"
                          value={cpuCores}
                          onUseMax={(max) => {
                            setValue('cpuCores', max, { shouldDirty: true })
                          }}
                        />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {t('limitsEditor.noCpu')}
                    </p>
                  )
                }
              />
            </div>

            <div>
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="swapEnabled"
                  render={({ field }) => (
                    <Switch
                      id="db-swap-enabled"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="db-swap-enabled">
                  {t('limitsEditor.swapLimit')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {t('limitsEditor.currently', {
                  value: formatBytes(database.resources?.swap_memory_bytes),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="swapEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="db-swap-mib">
                          {t('limitsEditor.limitMib')}
                        </FieldLabel>
                        <Input
                          id="db-swap-mib"
                          {...register('swapMib')}
                          inputMode="numeric"
                          placeholder="1024"
                        />
                        <FieldError errors={[formState.errors.swapMib]} />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {t('limitsEditor.noSwap')}
                    </p>
                  )
                }
              />
            </div>

            <div>
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="cpusetEnabled"
                  render={({ field }) => (
                    <Switch
                      id="db-cpuset-enabled"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="db-cpuset-enabled">
                  {t('limitsEditor.pinning')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {t('limitsEditor.currently', {
                  value: database.resources?.cpuset_cpus
                    ? database.resources.cpuset_cpus
                    : t('limitsEditor.notSet'),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="cpusetEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="db-cpuset-value">
                          {t('limitsEditor.cpusFormat')}
                        </FieldLabel>
                        <Input
                          id="db-cpuset-value"
                          {...register('cpusetValue')}
                          placeholder="0-3"
                        />
                        <FieldError errors={[formState.errors.cpusetValue]} />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {t('limitsEditor.noPinning')}
                    </p>
                  )
                }
              />
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={setResources.isPending}>
              {setResources.isPending
                ? t('limitsEditor.saving')
                : t('limitsEditor.save')}
            </Button>
          </div>
          {setResources.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{setResources.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}
