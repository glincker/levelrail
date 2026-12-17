import { Summary } from '@/components/ui/summary'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { QueryKey } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { EnvVarsForm, type EnvVarsFormProps } from '../EnvVarsForm'
import type { SharedEnvScope } from '../../queries/sharedEnv'
import {
  isSharedEnvInUse,
  useForceSetSharedEnv,
  useSharedEnvUsage,
} from '../../queries/sharedEnvUsage'
import { SharedEnvInUseDialog } from './SharedEnvInUseDialog'
import { SharedEnvUsedBy } from './SharedEnvUsedBy'

interface SaveMutation {
  isPending: boolean
  isError: boolean
  error: Error | null
  mutate: (
    vars: Record<string, string>,
    options: { onSuccess: () => void; onError: (error: Error) => void },
  ) => void
  reset: () => void
}

interface PendingSave {
  vars: Record<string, string>
  removed: string[]
  onSaved: () => void
}

type Props = Omit<
  EnvVarsFormProps,
  'values' | 'isPending' | 'errorMessage' | 'onSave'
> & {
  scope: SharedEnvScope
  id: string
  queryKey: QueryKey
  values: Record<string, string>
  setEnv: SaveMutation
}

// Plain shared var editor: a save that drops an inherited key asks first.
export function SharedEnvVarsEditor({
  scope,
  id,
  queryKey,
  values,
  setEnv,
  ...form
}: Props) {
  const [pending, setPending] = useState<PendingSave | null>(null)
  const force = useForceSetSharedEnv(scope, id, queryKey)

  function saved(onSaved: () => void) {
    onSaved()
    setPending(null)
    toast.add({ title: 'Variables saved.', type: 'success' })
  }

  return (
    <div className="space-y-2">
      <EnvVarsForm
        {...form}
        values={values}
        isPending={setEnv.isPending || force.isPending}
        errorMessage={
          setEnv.isError && !isSharedEnvInUse(setEnv.error)
            ? setEnv.error?.message
            : undefined
        }
        onSave={(vars, onSaved) => {
          setEnv.mutate(vars, {
            onSuccess: () => {
              saved(onSaved)
            },
            onError: (error) => {
              if (!isSharedEnvInUse(error)) return
              const removed = Object.keys(values).filter((k) => !(k in vars))
              setPending({ vars, removed, onSaved })
            },
          })
        }}
      />
      {Object.keys(values).length > 0 ? (
        <WhereUsed scope={scope} id={id} keys={Object.keys(values)} />
      ) : null}
      {pending ? (
        <SharedEnvInUseDialog
          scope={scope}
          id={id}
          keys={pending.removed}
          isPending={force.isPending}
          errorMessage={force.error?.message}
          onCancel={() => {
            setPending(null)
            setEnv.reset()
            force.reset()
          }}
          onConfirm={() => {
            force.mutate(pending.vars, {
              onSuccess: () => {
                setEnv.reset()
                saved(pending.onSaved)
              },
            })
          }}
        />
      ) : null}
    </div>
  )
}

// Loads usage only once opened, so the editor adds no request on mount.
function WhereUsed({
  scope,
  id,
  keys,
}: {
  scope: SharedEnvScope
  id: string
  keys: string[]
}) {
  const { t } = useTranslation('environments')
  const [open, setOpen] = useState(false)
  const query = useSharedEnvUsage(scope, id, open)
  return (
    <details
      className="text-sm"
      onToggle={(e) => {
        setOpen(e.currentTarget.open)
      }}
    >
      <Summary className="text-muted-foreground">
        {t('sharedUsage.title')}
      </Summary>
      {query.isLoading ? <p>{t('sharedUsage.loading')}</p> : null}
      {query.error ? (
        <p role="alert" className="text-destructive">
          {query.error.message}
        </p>
      ) : null}
      <ul className="mt-2 space-y-1">
        {(query.data ?? [])
          .filter((u) => keys.includes(u.key))
          .map((u) => (
            <li key={u.key} className="flex flex-wrap items-baseline gap-2">
              <span className="font-mono">{u.key}</span>
              <SharedEnvUsedBy usage={u} />
            </li>
          ))}
      </ul>
    </details>
  )
}

// ref: 32ac0ae0a383
