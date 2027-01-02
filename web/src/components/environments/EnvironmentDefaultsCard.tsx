import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import {
  environmentDefaultsQueryOptions,
  useClearEnvironmentDefaults,
  useSetEnvironmentDefaults,
  type EnvironmentDefaults,
} from '../../queries/environmentDefaults'

type Field = 'memory_mb' | 'cpu' | 'request_memory_mb' | 'request_cpu'

const FIELDS: Field[] = ['memory_mb', 'cpu', 'request_memory_mb', 'request_cpu']

function DefaultsForm({ d }: { d: EnvironmentDefaults }) {
  const { t } = useTranslation('teams')
  const set = useSetEnvironmentDefaults(d.environment_id)
  const clear = useClearEnvironmentDefaults(d.environment_id)
  const [draft, setDraft] = useState<Record<Field, string>>({
    memory_mb: String(d.memory_mb),
    cpu: String(d.cpu),
    request_memory_mb: String(d.request_memory_mb),
    request_cpu: String(d.request_cpu),
  })

  const fail = (e: unknown) => {
    toast.add({
      title:
        e instanceof ApiError
          ? e.message
          : t('errors.generic', { message: String(e) }),
      type: 'error',
    })
  }

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    const num = (f: Field) => Math.max(0, Number(draft[f]) || 0)
    set.mutate(
      {
        memory_mb: Math.floor(num('memory_mb')),
        cpu: num('cpu'),
        request_memory_mb: Math.floor(num('request_memory_mb')),
        request_cpu: num('request_cpu'),
      },
      {
        onSuccess: () =>
          toast.add({ title: t('envDefaults.saved'), type: 'success' }),
        onError: fail,
      },
    )
  }

  return (
    <form onSubmit={submit} className="space-y-3 border-t pt-4">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {FIELDS.map((f) => (
          <div key={f} className="space-y-1">
            <Label htmlFor={`env-defaults-${f}`}>
              {t(`envDefaults.fields.${f}`)}
            </Label>
            <Input
              id={`env-defaults-${f}`}
              type="number"
              min={0}
              step={f.includes('cpu') ? 0.1 : 1}
              value={draft[f]}
              onChange={(e) => {
                setDraft((v) => ({ ...v, [f]: e.target.value }))
              }}
            />
          </div>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm" disabled={set.isPending}>
          {t('envDefaults.save')}
        </Button>
        <ConfirmAction
          trigger={(openConfirm) => (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={clear.isPending}
              onClick={openConfirm}
            >
              {t('envDefaults.clear')}
            </Button>
          )}
          title={t('envDefaults.clearTitle')}
          consequences={[t('envDefaults.clearConsequence')]}
          confirmLabel={t('envDefaults.clear')}
          pending={clear.isPending}
          onConfirm={(close) => {
            clear.mutate(undefined, {
              onSuccess: () => {
                close()
                toast.add({ title: t('envDefaults.cleared'), type: 'success' })
              },
              onError: fail,
            })
          }}
        />
      </div>
    </form>
  )
}

export function EnvironmentDefaultsCard({
  environmentId,
}: {
  environmentId: string
}) {
  const { t } = useTranslation('teams')
  const { data: d } = useQuery(environmentDefaultsQueryOptions(environmentId))
  if (d === undefined) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('envDefaults.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('envDefaults.hint')}</p>
        {d.can_manage ? (
          <DefaultsForm key={JSON.stringify(d)} d={d} />
        ) : (
          <p className="text-xs text-muted-foreground">{t('quota.readOnly')}</p>
        )}
      </CardContent>
    </Card>
  )
}
