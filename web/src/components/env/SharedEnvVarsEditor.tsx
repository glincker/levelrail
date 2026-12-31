import { Summary } from '@/components/ui/summary'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { QueryKey } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { EnvVarsForm, type EnvVarsFormProps } from '../EnvVarsForm'
import { scopePath, type SharedEnvScope } from '../../queries/sharedEnv'
import { changedKeys, type KeyChanges } from '../../lib/sharedEnvApply'
import {
  fetchSharedEnvUsage,
  isSharedEnvInUse,
  useForceSetSharedEnv,
  useSharedEnvUsage,
  type SharedKeyUsage,
} from '../../queries/sharedEnvUsage'
import { holdEnvRevision } from '../../queries/sharedEnvRevision'
import { useSharedEnvRestartOffers } from './useSharedEnvRestartOffers'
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
  changes: KeyChanges
  /** Undefined when the usage of the removed keys could not be read. */
  usageBefore?: SharedKeyUsage[]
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
export function SharedEnvVarsEditor(props: Props) {
  // A pending restart offer belongs to one scope only.
  return <ScopedEditor key={`${props.scope}:${props.id}`} {...props} />
}

function ScopedEditor({ scope, id, queryKey, values, setEnv, ...form }: Props) {
  const [pending, setPending] = useState<PendingSave | null>(null)
  const [checking, setChecking] = useState(false)
  const { t } = useTranslation('uiShared')
  const { offerRestart, offers } = useSharedEnvRestartOffers(scope, id)
  const force = useForceSetSharedEnv(scope, id, queryKey)

  const envPath = `${scopePath(scope, id)}/env`
  const holdDraft = useCallback(
    (dirty: boolean) => {
      holdEnvRevision(envPath, dirty)
    },
    [envPath],
  )
  useEffect(
    () => () => {
      holdEnvRevision(envPath, false)
    },
    [envPath],
  )

  function saved(onSaved: () => void) {
    onSaved()
    setPending(null)
    toast.add({ title: t('envDiff.saved'), type: 'success' })
  }

  function save(vars: Record<string, string>, onSaved: () => void) {
    const changes = changedKeys(values, vars)
    const submit = (usageBefore?: SharedKeyUsage[]) => {
      setEnv.mutate(vars, {
        onSuccess: () => {
          saved(onSaved)
          void offerRestart(changes, usageBefore)
        },
        onError: (error) => {
          if (!isSharedEnvInUse(error)) return
          setPending({ vars, changes, usageBefore, onSaved })
        },
      })
    }
    if (changes.removed.length === 0) {
      submit([])
      return
    }
    // A removed key has no usage once saved, so read it first.
    setChecking(true)
    void fetchSharedEnvUsage(scope, id)
      .then(submit, () => {
        submit(undefined)
      })
      .finally(() => {
        setChecking(false)
      })
  }

  return (
    <div className="space-y-2">
      <EnvVarsForm
        {...form}
        values={values}
        isPending={checking || setEnv.isPending || force.isPending}
        errorMessage={
          setEnv.isError && !isSharedEnvInUse(setEnv.error)
            ? setEnv.error?.message
            : undefined
        }
        onSave={save}
        onDirtyChange={holdDraft}
      />
      {offers}
      {Object.keys(values).length > 0 ? (
        <WhereUsed scope={scope} id={id} keys={Object.keys(values)} />
      ) : null}
      {pending ? (
        <SharedEnvInUseDialog
          scope={scope}
          id={id}
          keys={pending.changes.removed}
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
                void offerRestart(pending.changes, pending.usageBefore)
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
