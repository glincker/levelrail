import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { LoadError } from './LoadError'

type Size = { memory_bytes: number; nano_cpus: number; replicas: number }

export type ComposeOverride = {
  service: string
  file: Size
  override: Size
  differs: boolean
}

const MIB = 1024 * 1024
const NANO = 1e9

async function send<T>(url: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

const field = (v: number, unit: number) => (v ? String(v / unit) : '')

function ServiceRow({ appId, row }: { appId: string; row: ComposeOverride }) {
  const { t } = useTranslation('compose')
  const queryClient = useQueryClient()
  const [memory, setMemory] = useState(field(row.override.memory_bytes, MIB))
  const [cpus, setCpus] = useState(field(row.override.nano_cpus, NANO))
  const [replicas, setReplicas] = useState(field(row.override.replicas, 1))
  const save = useMutation({
    mutationFn: (size: Size) =>
      send<ComposeOverride>(
        `/api/v1/apps/${encodeURIComponent(appId)}/compose/services/${encodeURIComponent(row.service)}/override`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(size),
        },
      ),
    onSuccess: (res) => {
      setMemory(field(res.override.memory_bytes, MIB))
      setCpus(field(res.override.nano_cpus, NANO))
      setReplicas(field(res.override.replicas, 1))
      toast.add({ title: t('sizes.saved'), type: 'success' })
      void queryClient.invalidateQueries()
    },
    onError: (err) => toast.add({ title: err.message, type: 'error' }),
  })
  const unlimited = t('sizes.unlimited')
  const inputs = [
    {
      label: t('sizes.memory'),
      value: memory,
      set: setMemory,
      hint: field(row.file.memory_bytes, MIB) || unlimited,
    },
    {
      label: t('sizes.cpus'),
      value: cpus,
      set: setCpus,
      hint: field(row.file.nano_cpus, NANO) || unlimited,
    },
    {
      label: t('sizes.replicas'),
      value: replicas,
      set: setReplicas,
      hint: String(row.file.replicas),
    },
  ]
  return (
    <li className="flex flex-wrap items-end gap-3">
      <span className="flex min-w-32 items-center gap-2 font-medium">
        {row.service}
        {row.differs ? (
          <Badge variant="outline">{t('sizes.differs')}</Badge>
        ) : null}
      </span>
      {inputs.map((i) => (
        <label key={i.label} className="grid w-32 gap-1">
          {i.label}
          <Input
            type="number"
            min={0}
            aria-label={`${row.service} ${i.label}`}
            value={i.value}
            placeholder={i.hint}
            onChange={(e) => i.set(e.target.value)}
          />
        </label>
      ))}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={save.isPending}
        onClick={() =>
          save.mutate({
            memory_bytes: Math.round(Number(memory) * MIB),
            nano_cpus: Math.round(Number(cpus) * NANO),
            replicas: Number(replicas),
          })
        }
      >
        {t('sizes.save')}
      </Button>
      {row.differs ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={save.isPending}
          onClick={() =>
            save.mutate({ memory_bytes: 0, nano_cpus: 0, replicas: 0 })
          }
        >
          {t('sizes.reset')}
        </Button>
      ) : null}
    </li>
  )
}

export function ComposeServiceSettings({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const list = useQuery({
    queryKey: ['composeOverrides', appId],
    queryFn: ({ signal }) =>
      send<{ services: ComposeOverride[] }>(
        `/api/v1/apps/${encodeURIComponent(appId)}/compose/overrides`,
        { signal },
      ),
  })
  if (list.isPending) return null
  if (list.isError)
    return (
      <LoadError
        title={t('sizes.title')}
        error={list.error}
        onRetry={() => void list.refetch()}
      />
    )
  if (!list.data.services?.length) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('sizes.title')}</CardTitle>
        <CardDescription>{t('sizes.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="space-y-3 text-sm">
          {list.data.services.map((row) => (
            <ServiceRow key={row.service} appId={appId} row={row} />
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: b1b802c9b824
