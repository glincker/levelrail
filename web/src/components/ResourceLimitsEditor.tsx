import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm, useWatch, type Control } from 'react-hook-form'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import { ChevronRightGlassIcon, CpuGlassIcon } from '@thesvg/ui-react'
import type { AppDetail, ServiceResources } from '../types/appDetail'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useUpdateApp } from '../queries/apps'
import { useAppMetricsRow } from '../queries/appsMetrics'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { deployStatusQueryOptions } from '../queries/deploys'
import { DEFAULT_APP_SIZE, type AppSize } from '../lib/appSizes'
import { CpuWeightNotice } from './CpuWeightNotice'
import { CapacityFitHint } from './CapacityFitHint'
import { ResourceSizeCards } from './ResourceSizeCards'
import { GpuResourceField } from './GpuResourceField'
import { gpuFromForm, gpuMode } from '../lib/gpuRequest'
import { formatBytes, formatNanoCpus } from '../lib/format'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import { NodeCapacityHint } from './NodeCapacityHint'
import { AppLimitBar } from './LimitBar'
import { SaveEffect } from './SaveEffect'
import { resourceSetting } from '../lib/saveEffects'

// Unit choice: memory is collected as a single whole-number MiB field
// rather than a "value + unit" pair. formatBytes (lib/format.ts) already
// steps through B/KiB/MiB/GiB/TiB for display, but round-tripping through
// a unit picker here would risk exactly the lossy-conversion problem the
// task called out (entering "0.5" GiB and saving something like
// "536870912.0000001" bytes from float drift). A single MiB integer
// field multiplies by 1_048_576 (2^20) with no fractional step, so
// memoryMib -> memory_bytes -> memoryMib is exact in both directions,
// and formatBytes of whatever gets saved always prints a round number.
// Larger apps that want GiB just type the MiB equivalent (e.g. 4096 for
// 4 GiB); that is a fair tradeoff for staying lossless.
// cpusetPattern mirrors internal/spec/schema/app.schema.json's own
// resources.cpuSet pattern exactly: Docker's cpuset-cpus format, e.g.
// "0-3" or "0,2".
const cpusetPattern = /^[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*$/

// Docker refuses smaller values at deploy; the API only rejects negative ones.
const MIN_MEMORY_MIB = 6
const MIN_CPU_CORES = 0.01

function hasReversedRange(cpuset: string): boolean {
  return cpuset.split(',').some((part) => {
    const [from, to] = part.split('-')
    return to !== undefined && Number(from) > Number(to)
  })
}

const READ_ONLY_ROOT = ['inherit', 'on', 'off'] as const

function readOnlyRootChoice(value?: boolean) {
  if (value === undefined) return 'inherit'
  return value ? 'on' : 'off'
}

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
    gpuMode: z.enum(['off', 'all', 'count', 'devices']),
    gpuCount: z.string().trim(),
    readOnlyRoot: z.enum(READ_ONLY_ROOT),
  })
  .superRefine((data, ctx) => {
    if (data.gpuMode === 'count' && !/^[1-9][0-9]*$/.test(data.gpuCount)) {
      ctx.addIssue({
        code: 'custom',
        message: 'resources.gpu.positive',
        path: ['gpuCount'],
      })
    }
    if (data.memoryEnabled) {
      const n = Number(data.memoryMib)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.positiveMib',
          path: ['memoryMib'],
        })
      } else if (!Number.isInteger(n)) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.memoryWhole',
          path: ['memoryMib'],
        })
      } else if (n < MIN_MEMORY_MIB) {
        ctx.addIssue({
          code: 'custom',
          message: 'appRows:limits.minMemory',
          path: ['memoryMib'],
        })
      }
    }
    if (data.cpuEnabled) {
      const n = Number(data.cpuCores)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.positiveCores',
          path: ['cpuCores'],
        })
      } else if (n < MIN_CPU_CORES) {
        ctx.addIssue({
          code: 'custom',
          message: 'appRows:limits.minCpu',
          path: ['cpuCores'],
        })
      }
    }
    if (data.swapEnabled) {
      if (!data.memoryEnabled) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.swapNeedsMemory',
          path: ['swapMib'],
        })
      }
      const n = Number(data.swapMib)
      if (!Number.isFinite(n) || n <= 0) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.positiveMib',
          path: ['swapMib'],
        })
      } else if (!Number.isInteger(n)) {
        ctx.addIssue({
          code: 'custom',
          message: 'resources.editor.swapWhole',
          path: ['swapMib'],
        })
      } else if (data.memoryEnabled) {
        // Docker's MemorySwap is memory+swap combined, not swap on top
        // of memory, so a value below the memory limit is nonsensical.
        const memoryN = Number(data.memoryMib)
        if (Number.isFinite(memoryN) && n < memoryN) {
          ctx.addIssue({
            code: 'custom',
            message: 'resources.editor.swapBelowMemory',
            path: ['swapMib'],
          })
        }
      }
    }
    if (data.cpusetEnabled && !cpusetPattern.test(data.cpusetValue)) {
      ctx.addIssue({
        code: 'custom',
        message: 'resources.editor.cpuList',
        path: ['cpusetValue'],
      })
    } else if (data.cpusetEnabled && hasReversedRange(data.cpusetValue)) {
      ctx.addIssue({
        code: 'custom',
        message: 'appRows:limits.cpusetOrder',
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
    gpuMode: gpuMode(resources?.gpu),
    gpuCount: String(Math.max(resources?.gpu?.count ?? 1, 1)),
    readOnlyRoot: readOnlyRootChoice(resources?.read_only_rootfs),
  }
}

function ReadOnlyRootField({
  control,
}: {
  control: Control<ResourcesFormValues>
}) {
  const { t } = useTranslation('appPages')
  return (
    <div className="rounded-md border border-border p-3">
      <Field>
        <FieldLabel htmlFor="read-only-root">
          {t('resources.editor.readOnlyRoot')}
        </FieldLabel>
        <Controller
          control={control}
          name="readOnlyRoot"
          render={({ field }) => (
            <Select
              value={field.value}
              onValueChange={(v) => {
                if (v) field.onChange(v)
              }}
            >
              <SelectTrigger id="read-only-root" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {READ_ONLY_ROOT.map((mode) => (
                  <SelectItem key={mode} value={mode}>
                    {t(`resources.editor.readOnlyRootMode.${mode}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
        <FieldDescription>
          {t('resources.editor.readOnlyRootHint')}
        </FieldDescription>
      </Field>
    </div>
  )
}

// A limit that is toggled off is sent as 0 rather than omitted, matching
// formatBytes/formatNanoCpus's own `<= 0` check (lib/format.ts) for what
// "not set" means on this wire shape: since PUT is a full replace, an
// explicit 0 is the unambiguous way to clear a previously-set limit
// rather than relying on JSON key omission producing the same zero value.
function toResources(
  values: ResourcesFormValues,
  current?: ServiceResources | null,
): ServiceResources {
  return {
    // Fields this form does not edit (shm, requests, IO) must survive the replace.
    ...current,
    // undefined is dropped from the JSON body, which means inherit.
    read_only_rootfs:
      values.readOnlyRoot === 'inherit'
        ? undefined
        : values.readOnlyRoot === 'on',
    gpu: gpuFromForm(values.gpuMode, values.gpuCount, current?.gpu),
    memory_bytes: values.memoryEnabled
      ? Math.round(Number(values.memoryMib)) * 1_048_576
      : 0,
    nano_cpus: values.cpuEnabled
      ? Math.round(Number(values.cpuCores) * 1_000_000_000)
      : 0,
    swap_memory_bytes: values.swapEnabled
      ? Math.round(Number(values.swapMib)) * 1_048_576
      : 0,
    cpuset_cpus: values.cpusetEnabled ? values.cpusetValue : '',
  }
}

// Same full-replace-PUT pattern as DomainEditor/EnvEditor/
// HealthCheckEditor, bound to AppDetail.resources. `values` +
// `resetOptions.keepDirtyValues` preserved for the same reason: this
// editor sits on the same AppDetail prop as the others and must not let a
// background refetch stomp unsaved edits in a sibling editor.
export function ResourceLimitsEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('common')
  const { t: tp } = useTranslation('appPages')
  const { t: tr } = useTranslation('appRows')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const notifyRestartRequired = useRestartRequiredToast()
  const { data: conditions } = useQuery(deployStatusQueryOptions(app.name))
  // Averaged across replicas, so it compares with the per container limit.
  const usedBytes = useAppMetricsRow(app.name).data?.memory_usage_bytes
  const {
    control,
    register,
    handleSubmit,
    formState,
    reset,
    getValues,
    setValue,
  } = useForm<ResourcesFormValues>({
    resolver: zodResolver(resourcesSchema),
    values: toFieldValues(app.resources),
    resetOptions: { keepDirtyValues: true },
  })
  const [memoryEnabled, memoryMib, cpuEnabled, cpuCores] = useWatch({
    control,
    name: ['memoryEnabled', 'memoryMib', 'cpuEnabled', 'cpuCores'],
  })
  const [gpuSelected, gpuCount] = useWatch({
    control,
    name: ['gpuMode', 'gpuCount'],
  })
  const [moreOpen, setMoreOpen] = useState(
    Boolean(app.resources?.swap_memory_bytes || app.resources?.cpuset_cpus),
  )
  // A hidden field must never hold the error that blocks the save.
  const showMore =
    moreOpen ||
    Boolean(formState.errors.swapMib || formState.errors.cpusetValue)

  const put = <K extends keyof ResourcesFormValues>(
    key: K,
    value: ResourcesFormValues[K],
  ) => {
    setValue(key, value as never, {
      shouldDirty: true,
      shouldValidate: formState.isSubmitted,
    })
  }

  function fillIfBlank(
    key: 'memoryMib' | 'cpuCores' | 'swapMib' | 'cpusetValue',
    suggestion: string,
  ) {
    if (getValues(key).trim() === '') put(key, suggestion)
  }

  function pickSize(size: AppSize | null) {
    put('memoryEnabled', size !== null)
    put('cpuEnabled', size !== null)
    if (!size) {
      // Swap is only valid together with a memory limit.
      put('swapEnabled', false)
      return
    }
    put('memoryMib', String(size.memoryMiB))
    put('cpuCores', String(size.cpus))
    if (
      getValues('swapEnabled') &&
      Number(getValues('swapMib')) < size.memoryMiB
    ) {
      put('swapMib', String(size.memoryMiB * 2))
    }
  }

  const unsavedGuard = useUnsavedGuard(formState.isDirty)

  const translated = (error?: { message?: string }) =>
    error?.message ? { message: tp(error.message) } : undefined

  const onSubmit = handleSubmit((values) => {
    updateApp.mutate(
      { name: app.name, resources: toResources(values, app.resources) },
      {
        onSuccess: (updated) => {
          reset(values)
          // The backend pushes the new limits onto a running container
          // live (internal/api/apps.go's applyResourcesLiveToReplicas)
          // whenever one exists; only fall back to the restart-required
          // prompt when it genuinely couldn't (no container running yet).
          if (updated.resources_applied_live) {
            toast.add({
              title: tp('resources.editor.updated'),
              type: 'success',
            })
          } else {
            notifyRestartRequired(app.name, tp('resources.editor.saved'))
          }
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <CpuGlassIcon className="size-5" />
          {tp('resources.editor.title')}
          <InfoTip>
            {tp('resources.tips.limits')}
            {app.memory_from_template
              ? ` ${t('templateDefaults.memoryNote')}`
              : null}
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <CpuWeightNotice conditions={conditions} />
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <ResourceSizeCards
            values={{ memoryEnabled, memoryMib, cpuEnabled, cpuCores }}
            onPick={pickSize}
          />
          <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-2">
            <div className="rounded-md border border-border p-3">
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="memoryEnabled"
                  render={({ field }) => (
                    <Switch
                      id="memory-enabled"
                      checked={field.value}
                      onCheckedChange={(on) => {
                        field.onChange(on)
                        if (on)
                          fillIfBlank(
                            'memoryMib',
                            String(DEFAULT_APP_SIZE.memoryMiB),
                          )
                      }}
                    />
                  )}
                />
                <FieldLabel htmlFor="memory-enabled">
                  {tp('resources.editor.memory')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {tp('resources.editor.current', {
                  value: formatBytes(app.resources?.memory_bytes),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="memoryEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="memory-mib">
                          {tp('resources.editor.limitMib')}
                        </FieldLabel>
                        <Input
                          id="memory-mib"
                          {...register('memoryMib')}
                          inputMode="numeric"
                          placeholder="512"
                        />
                        <FieldError
                          errors={[translated(formState.errors.memoryMib)]}
                        />
                        {usedBytes !== undefined &&
                        Number(memoryMib) >= MIN_MEMORY_MIB &&
                        Number(memoryMib) * 1_048_576 < usedBytes ? (
                          <p
                            role="status"
                            className="text-xs text-tone-warning"
                          >
                            {tr('limits.belowUsage', {
                              used: formatBytes(usedBytes),
                            })}
                          </p>
                        ) : null}
                        <AppLimitBar
                          appName={app.name}
                          nodeId={app.node_id}
                          dimension="memory"
                          value={memoryMib}
                        />
                        <NodeCapacityHint
                          nodeId={app.node_id}
                          dimension="memory"
                        />
                        <CapacityFitHint
                          nodeId={app.node_id}
                          dimension="memory"
                          value={memoryMib}
                          onUseMax={(max) => {
                            put('memoryMib', max)
                          }}
                        />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {tp('resources.editor.noMemory')}
                    </p>
                  )
                }
              />
            </div>

            <div className="rounded-md border border-border p-3">
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="cpuEnabled"
                  render={({ field }) => (
                    <Switch
                      id="cpu-enabled"
                      checked={field.value}
                      onCheckedChange={(on) => {
                        field.onChange(on)
                        if (on)
                          fillIfBlank('cpuCores', String(DEFAULT_APP_SIZE.cpus))
                      }}
                    />
                  )}
                />
                <FieldLabel htmlFor="cpu-enabled">
                  {tp('resources.editor.cpu')}
                </FieldLabel>
              </Field>
              <FieldDescription className="mt-1">
                {tp('resources.editor.current', {
                  value: formatNanoCpus(app.resources?.nano_cpus),
                })}
              </FieldDescription>
              <Controller
                control={control}
                name="cpuEnabled"
                render={({ field }) =>
                  field.value ? (
                    <FieldGroup className="mt-3 gap-2">
                      <Field>
                        <FieldLabel htmlFor="cpu-cores">
                          {tp('resources.editor.limitCores')}
                        </FieldLabel>
                        <Input
                          id="cpu-cores"
                          {...register('cpuCores')}
                          inputMode="decimal"
                          placeholder="0.5"
                        />
                        <FieldError
                          errors={[translated(formState.errors.cpuCores)]}
                        />
                        <AppLimitBar
                          appName={app.name}
                          nodeId={app.node_id}
                          dimension="cpu"
                          value={cpuCores}
                        />
                        <NodeCapacityHint
                          nodeId={app.node_id}
                          dimension="cpu"
                        />
                        <CapacityFitHint
                          nodeId={app.node_id}
                          dimension="cpu"
                          value={cpuCores}
                          onUseMax={(max) => {
                            put('cpuCores', max)
                          }}
                        />
                      </Field>
                    </FieldGroup>
                  ) : (
                    <p className="mt-3 text-sm text-muted-foreground">
                      {tp('resources.editor.noCpu')}
                    </p>
                  )
                }
              />
            </div>
          </div>
          <ReadOnlyRootField control={control} />
          <GpuResourceField
            nodeId={app.node_id}
            mode={gpuSelected}
            count={gpuCount}
            error={formState.errors.gpuCount?.message}
            hasDevices={Boolean(app.resources?.gpu?.device_ids?.length)}
            onMode={(mode) => {
              put('gpuMode', mode)
            }}
            onCount={(count) => {
              put('gpuCount', count)
            }}
          />
          <Collapsible open={showMore} onOpenChange={setMoreOpen}>
            <CollapsibleTrigger className="group flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground">
              <ChevronRightGlassIcon
                className="size-5 transition-transform group-data-[panel-open]:rotate-90 motion-reduce:transition-none"
                aria-hidden="true"
              />
              {tr('sizes.more')}
            </CollapsibleTrigger>
            <CollapsiblePanel className="grid grid-cols-1 items-start gap-3 pt-3 sm:grid-cols-2">
              <div className="rounded-md border border-border p-3">
                <Field orientation="horizontal">
                  <Controller
                    control={control}
                    name="swapEnabled"
                    render={({ field }) => (
                      <Switch
                        id="swap-enabled"
                        checked={field.value}
                        onCheckedChange={(on) => {
                          field.onChange(on)
                          if (on)
                            fillIfBlank(
                              'swapMib',
                              String(
                                (Number(getValues('memoryMib')) ||
                                  DEFAULT_APP_SIZE.memoryMiB) * 2,
                              ),
                            )
                        }}
                      />
                    )}
                  />
                  <FieldLabel htmlFor="swap-enabled">
                    {tp('resources.editor.swap')}
                  </FieldLabel>
                </Field>
                <FieldDescription className="mt-1">
                  {tp('resources.editor.current', {
                    value: formatBytes(app.resources?.swap_memory_bytes),
                  })}
                </FieldDescription>
                <Controller
                  control={control}
                  name="swapEnabled"
                  render={({ field }) =>
                    field.value ? (
                      <FieldGroup className="mt-3 gap-2">
                        <Field>
                          <FieldLabel htmlFor="swap-mib">
                            {tp('resources.editor.limitMib')}
                          </FieldLabel>
                          <Input
                            id="swap-mib"
                            {...register('swapMib')}
                            inputMode="numeric"
                            placeholder="1024"
                          />
                          <FieldError
                            errors={[translated(formState.errors.swapMib)]}
                          />
                        </Field>
                      </FieldGroup>
                    ) : (
                      <p className="mt-3 text-sm text-muted-foreground">
                        {tp('resources.editor.noSwap')}
                      </p>
                    )
                  }
                />
              </div>

              <div className="rounded-md border border-border p-3">
                <Field orientation="horizontal">
                  <Controller
                    control={control}
                    name="cpusetEnabled"
                    render={({ field }) => (
                      <Switch
                        id="cpuset-enabled"
                        checked={field.value}
                        onCheckedChange={(on) => {
                          field.onChange(on)
                          if (on) fillIfBlank('cpusetValue', '0')
                        }}
                      />
                    )}
                  />
                  <FieldLabel htmlFor="cpuset-enabled">
                    {tp('resources.editor.pinning')}
                  </FieldLabel>
                </Field>
                <FieldDescription className="mt-1">
                  {tp('resources.editor.current', {
                    value:
                      app.resources?.cpuset_cpus ||
                      tp('resources.editor.notSet'),
                  })}
                </FieldDescription>
                <Controller
                  control={control}
                  name="cpusetEnabled"
                  render={({ field }) =>
                    field.value ? (
                      <FieldGroup className="mt-3 gap-2">
                        <Field>
                          <FieldLabel htmlFor="cpuset-value">
                            {tp('resources.editor.cpusLabel')}
                          </FieldLabel>
                          <Input
                            id="cpuset-value"
                            {...register('cpusetValue')}
                            placeholder="0-3"
                          />
                          <FieldError
                            errors={[translated(formState.errors.cpusetValue)]}
                          />
                        </Field>
                      </FieldGroup>
                    ) : (
                      <p className="mt-3 text-sm text-muted-foreground">
                        {tp('resources.editor.noPinning')}
                      </p>
                    )
                  }
                />
              </div>
            </CollapsiblePanel>
          </Collapsible>
          <SaveEffect
            setting={resourceSetting({
              readOnlyRoot: Boolean(formState.dirtyFields.readOnlyRoot),
              gpu: Boolean(
                formState.dirtyFields.gpuMode || formState.dirtyFields.gpuCount,
              ),
              limitRemoved: (
                [
                  'memoryEnabled',
                  'cpuEnabled',
                  'swapEnabled',
                  'cpusetEnabled',
                ] as const
              ).some((k) => formState.dirtyFields[k] && !getValues(k)),
            })}
            dirty={formState.isDirty}
            copies={app.replicas}
          />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending
                ? tp('resources.editor.saving')
                : tp('resources.editor.save')}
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
