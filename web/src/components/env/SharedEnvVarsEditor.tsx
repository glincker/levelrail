import { Summary } from '@/components/ui/summary'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { QueryKey } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { EnvVarsForm, type EnvVarsFormProps } from '../EnvVarsForm'
import type { SharedEnvScope } from '../../queries/sharedEnv'
import {
  buildOffer,
  changedKeys,
  EMPTY_OFFER,
  mergeOffers,
  type ApplyOffer,
  type KeyChanges,
} from '../../lib/sharedEnvApply'
import {
  fetchSharedEnvUsage,
  isSharedEnvInUse,
  useForceSetSharedEnv,
  useSharedEnvUsage,
  type SharedKeyUsage,
} from '../../queries/sharedEnvUsage'
import { SharedEnvApplyPanel } from './SharedEnvApplyPanel'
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

interface OfferPanel {
  id: number
  offer: ApplyOffer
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
  const { t } = useTranslation('environments')
  const [pending, setPending] = useState<PendingSave | null>(null)
  const [checking, setChecking] = useState(false)
  // At most the running (or just finished) panel and the one waiting for it.
  const [panels, setPanels] = useState<OfferPanel[]>([])
  const [checkError, setCheckError] = useState<string>()
  const [runningId, setRunningId] = useState<number>()
  // Read after awaits, where the state of the render is stale.
  const running = useRef<number>(undefined)
  // Apps an earlier save left on the old value, offered again with the next one.
  const carry = useRef<ApplyOffer>(EMPTY_OFFER)
  // What was saved while a run was going.
  const held = useRef<ApplyOffer>(EMPTY_OFFER)
  const panelIds = useRef(0)
  const saves = useRef(0)
  const force = useForceSetSharedEnv(scope, id, queryKey)

  function saved(onSaved: () => void) {
    onSaved()
    setPending(null)
    toast.add({ title: 'Variables saved.', type: 'success' })
  }

  async function offerRestart(
    changes: KeyChanges,
    usageBefore?: SharedKeyUsage[],
  ) {
    if (changes.changed.length === 0) return
    const n = ++saves.current
    try {
      if (!usageBefore) throw new Error('')
      const after = await fetchSharedEnvUsage(scope, id)
      const fresh = buildOffer(changes, usageBefore, after)
      const busy = running.current
      const target = busy === undefined ? carry : held
      target.current = mergeOffers(target.current, fresh)
      if (n !== saves.current) return
      setCheckError(undefined)
      showOffer(target.current, busy)
    } catch (err) {
      if (n !== saves.current) return
      setCheckError(err instanceof Error ? err.message : '')
      const busy = running.current
      setPanels((prev) => prev.filter((p) => p.id === busy))
    }
  }

  // Keeps the panel named by keep (a run going or just over) above the new one.
  function showOffer(offer: ApplyOffer, keep?: number) {
    const next = { id: ++panelIds.current, offer }
    setPanels((prev) => [...prev.filter((p) => p.id === keep), next])
  }

  function started(panelId: number) {
    running.current = panelId
    setRunningId(panelId)
  }

  function finished(panelId: number, left: string[]) {
    running.current = undefined
    setRunningId(undefined)
    const prior =
      left.length > 0 ? { ...carry.current, apps: left } : EMPTY_OFFER
    const waiting = held.current
    held.current = EMPTY_OFFER
    if (waiting === EMPTY_OFFER) {
      carry.current = prior
      return
    }
    carry.current = mergeOffers(prior, waiting)
    showOffer(carry.current, panelId)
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
      />
      {panels.map((panel, i) => (
        <SharedEnvApplyPanel
          key={panel.id}
          offer={panel.offer}
          blocked={runningId !== undefined && runningId !== panel.id}
          superseded={i < panels.length - 1}
          onStart={() => {
            started(panel.id)
          }}
          onFinished={(left) => {
            finished(panel.id, left)
          }}
        />
      ))}
      {checkError !== undefined ? (
        <p role="alert" className="text-sm text-destructive">
          {t('sharedApply.checkFailed', { error: checkError })}
        </p>
      ) : null}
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
