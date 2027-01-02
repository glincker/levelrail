import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useFieldArray, useForm } from 'react-hook-form'
import { z } from 'zod'
import { NetworkGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import type { AppDetail } from '../types/appDetail'
import type { PublishedPort } from '../types/publishedPort'
import { useUpdateApp } from '../queries/apps'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Field,
  FieldDescription,
  FieldError,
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
import { toast } from '@/components/ui/toast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { PublishedPortError } from './PublishedPortError'
import { SaveEffect } from './SaveEffect'

const BIND_MODES = ['private', 'public', 'custom'] as const
const PROTOCOLS = ['tcp', 'udp'] as const

interface Messages {
  range: string
  duplicate: string
  ip: string
}

function schema(m: Messages) {
  const port = z
    .string()
    .trim()
    .refine(
      (v) => /^\d+$/.test(v) && Number(v) >= 1 && Number(v) <= 65535,
      m.range,
    )
  return z
    .object({
      bindMode: z.enum(BIND_MODES),
      customBind: z.string().trim(),
      ports: z.array(
        z.object({
          host: port,
          container: port,
          protocol: z.enum(PROTOCOLS),
          // Per port bind has no control here; it must survive a save.
          bind: z.enum(['private', 'public']).optional(),
        }),
      ),
    })
    .superRefine((data, ctx) => {
      if (data.bindMode === 'custom' && data.customBind === '') {
        ctx.addIssue({ code: 'custom', message: m.ip, path: ['customBind'] })
      }
      const seen = new Set<string>()
      data.ports.forEach((p, i) => {
        const key = `${p.host}/${p.protocol}`
        if (seen.has(key)) {
          ctx.addIssue({
            code: 'custom',
            message: m.duplicate,
            path: ['ports', i, 'host'],
          })
        }
        seen.add(key)
      })
    })
}

type Values = z.infer<ReturnType<typeof schema>>

function toValues(app: AppDetail): Values {
  const known =
    app.bind_address === 'private' || app.bind_address === 'public'
      ? app.bind_address
      : null
  return {
    bindMode: known ?? 'custom',
    customBind: known ? '' : app.bind_address,
    ports: (app.published_ports ?? []).map((p) => ({
      host: String(p.host_port),
      container: String(p.container_port),
      protocol: p.protocol,
      bind: p.bind,
    })),
  }
}

/** The row a server refusal names, as in "host port 8080/tcp ...". */
function rowOfError(message: string, ports: Values['ports']): number {
  const match = /(\d+)\/(tcp|udp)/.exec(message)
  if (!match) return -1
  return ports.findIndex(
    (p) => Number(p.host) === Number(match[1]) && p.protocol === match[2],
  )
}

export function PublishedPortsEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('publishedPorts')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const {
    control,
    register,
    handleSubmit,
    watch,
    setValue,
    formState,
    reset,
    getValues,
  } = useForm<Values>({
    resolver: zodResolver(
      schema({
        range: t('portRange'),
        duplicate: t('duplicate'),
        ip: t('ipRequired'),
      }),
    ),
    values: toValues(app),
    resetOptions: { keepDirtyValues: true },
  })
  const { fields, append, remove } = useFieldArray({ control, name: 'ports' })
  const guard = useUnsavedGuard(formState.isDirty)
  const bindMode = watch('bindMode')
  const rows = watch('ports')
  const failedRow = updateApp.isError
    ? rowOfError(updateApp.error.message, rows)
    : -1
  const serverError = updateApp.isError ? (
    <PublishedPortError
      error={updateApp.error}
      onUsePort={
        failedRow >= 0
          ? (p) => {
              setValue(`ports.${failedRow}.host`, String(p), {
                shouldDirty: true,
              })
              updateApp.reset()
            }
          : undefined
      }
    />
  ) : null

  const onSubmit = handleSubmit((values) => {
    const submitted = getValues()
    const ports: PublishedPort[] = values.ports.map((p) => ({
      host_port: Number(p.host),
      container_port: Number(p.container),
      protocol: p.protocol,
      ...(p.bind ? { bind: p.bind } : {}),
    }))
    updateApp.mutate(
      {
        name: app.name,
        bind_address:
          values.bindMode === 'custom' ? values.customBind : values.bindMode,
        published_ports: ports,
      },
      {
        onSuccess: () => {
          reset(submitted)
          toast.add({ title: t('saved'), type: 'success' })
        },
      },
    )
  })

  return (
    <Card>
      {guard}
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <NetworkGlassIcon className="size-5" />
          {t('title')}
          <InfoTip>{t('tip')}</InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <Field className="max-w-56">
            <FieldLabel htmlFor="published-bind">{t('interface')}</FieldLabel>
            <Controller
              control={control}
              name="bindMode"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger id="published-bind" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {BIND_MODES.map((value) => (
                      <SelectItem key={value} value={value}>
                        {t(`bind.${value}`)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
            <FieldDescription>{t('interfaceHint')}</FieldDescription>
          </Field>
          {bindMode === 'custom' ? (
            <Field className="max-w-48">
              <FieldLabel htmlFor="published-ip">{t('ip')}</FieldLabel>
              <Input
                id="published-ip"
                placeholder="10.0.0.5"
                {...register('customBind')}
              />
              <FieldError errors={[formState.errors.customBind]} />
            </Field>
          ) : null}
          {fields.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('empty')}</p>
          ) : (
            <ul className="space-y-3">
              {fields.map((field, index) => (
                <li key={field.id} className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Input
                      {...register(`ports.${index}.host`)}
                      className="w-28"
                      inputMode="numeric"
                      placeholder={t('host')}
                      aria-label={t('hostLabel', { n: index + 1 })}
                    />
                    <Input
                      {...register(`ports.${index}.container`)}
                      className="w-28"
                      inputMode="numeric"
                      placeholder={t('container')}
                      aria-label={t('containerLabel', { n: index + 1 })}
                    />
                    <Controller
                      control={control}
                      name={`ports.${index}.protocol`}
                      render={({ field: protocol }) => (
                        <Select
                          value={protocol.value}
                          onValueChange={protocol.onChange}
                        >
                          <SelectTrigger
                            className="w-24"
                            aria-label={t('protocolLabel', { n: index + 1 })}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {PROTOCOLS.map((value) => (
                              <SelectItem key={value} value={value}>
                                {value}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      )}
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      onClick={() => {
                        remove(index)
                        updateApp.reset()
                      }}
                    >
                      <XGlassIcon size="1.4em" />
                      <span className="sr-only">
                        {t('remove', { n: index + 1 })}
                      </span>
                    </Button>
                  </div>
                  <FieldError
                    errors={[
                      formState.errors.ports?.[index]?.host,
                      formState.errors.ports?.[index]?.container,
                    ]}
                  />
                  {failedRow === index ? serverError : null}
                </li>
              ))}
            </ul>
          )}
          <SaveEffect
            setting="appPublishedPorts"
            dirty={formState.isDirty}
            copies={app.replicas}
          />
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                append({ host: '', container: '', protocol: 'tcp' })
              }}
            >
              <PlusGlassIcon size="1.4em" />
              {t('add')}
            </Button>
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending ? t('saving') : t('save')}
            </Button>
          </div>
          {failedRow < 0 ? serverError : null}
        </form>
      </CardContent>
    </Card>
  )
}

// ref: 2760966acd7b
