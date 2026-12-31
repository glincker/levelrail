import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

type Assertion = { query: string; op: string; expected?: string }

const OPS = ['true', 'equals', 'at_least'] as const

const path = (db: string) =>
  `/api/v1/databases/${encodeURIComponent(db)}/drill-assertion`

function Form({ database, saved }: { database: string; saved: Assertion }) {
  const { t } = useTranslation('backups')
  const [query, setQuery] = useState(saved.query)
  const [op, setOp] = useState(saved.op || 'true')
  const [expected, setExpected] = useState(saved.expected ?? '')
  const save = useApiMutation({
    fn: () =>
      apiRequest<Assertion>(path(database), {
        method: 'PUT',
        body: { query, op, expected },
        fallbackMessage: 'save drill assertion failed',
      }),
    invalidate: [['drill-assertion', database]],
    onSuccess: () => {
      toast.add({ title: t('drillAssert.saved'), type: 'success' })
    },
    onError: (err) => {
      toast.add({
        title: t('drillAssert.failed'),
        description: err.message,
        type: 'error',
      })
    },
  })
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(undefined)
      }}
    >
      <p className="text-xs text-muted-foreground">{t('drillAssert.hint')}</p>
      <Textarea
        rows={2}
        className="font-mono"
        aria-label={t('drillAssert.label')}
        placeholder="SELECT count(*) FROM orders WHERE created_at > now() - interval '2 days'"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value)
        }}
      />
      <div className="flex flex-wrap items-center gap-2">
        <NativeSelect
          aria-label={t('drillAssert.label')}
          value={op}
          onChange={(e) => {
            setOp(e.target.value)
          }}
        >
          {OPS.map((o) => (
            <option key={o} value={o}>
              {t(`drillAssert.op.${o}`)}
            </option>
          ))}
        </NativeSelect>
        {op === 'true' ? null : (
          <Input
            className="w-32"
            aria-label={t('drillAssert.expected')}
            placeholder={t('drillAssert.expected')}
            value={expected}
            onChange={(e) => {
              setExpected(e.target.value)
            }}
          />
        )}
        <Button type="submit" size="sm" disabled={save.isPending}>
          {t('drillAssert.save')}
        </Button>
      </div>
    </form>
  )
}

/** DrillAssertionForm edits the query restore drills must satisfy. It stays hidden without query access. */
export function DrillAssertionForm({ database }: { database: string }) {
  const { t } = useTranslation('backups')
  const { data } = useQuery({
    queryKey: ['drill-assertion', database] as const,
    queryFn: ({ signal }) =>
      apiRequest<Assertion>(path(database), {
        method: 'GET',
        fallbackMessage: 'load drill assertion failed',
        signal,
      }),
    retry: false,
  })
  if (!data) return null
  return (
    <details className="w-full">
      <summary className="cursor-pointer text-sm">
        {t('drillAssert.label')}
      </summary>
      <div className="pt-2">
        <Form database={database} saved={data} />
      </div>
    </details>
  )
}

// ref: d3607bade182
