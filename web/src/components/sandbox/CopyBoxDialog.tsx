import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import {
  needsCard,
  useCreateBox,
  useForkBox,
  useSaveSnapshot,
  type InstaboxBox,
  type InstaboxSnapshot,
} from '../../queries/instabox'
import { CardRequired } from './CardRequired'
import {
  isBoxName,
  isSnapshotName,
  TTL_SECONDS,
  TTLS,
  type Ttl,
} from './boxOptions'

export type CopySource =
  | { mode: 'fork' | 'snapshot'; box: InstaboxBox }
  | { mode: 'restore'; snapshot: InstaboxSnapshot; confirm: boolean }

const TEXT = {
  fork: {
    title: 'copy.forkTitle',
    subtitle: 'copy.forkSubtitle',
    submit: 'copy.fork',
    pending: 'copy.forking',
  },
  snapshot: {
    title: 'copy.saveTitle',
    subtitle: 'copy.saveSubtitle',
    submit: 'copy.save',
    pending: 'copy.saving',
  },
  restore: {
    title: 'copy.restoreTitle',
    subtitle: 'newBox.subtitle',
    submit: 'newBox.submit',
    pending: 'newBox.pending',
  },
} as const

/** Names a fork, a snapshot, or a box started from a snapshot. */
export default function CopyBoxDialog({
  account,
  source,
  onMade,
  onClose,
}: {
  account: string
  source: CopySource
  onMade: (box: InstaboxBox) => void
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const sourceBox = source.mode === 'restore' ? null : source.box
  const fork = useForkBox(account, sourceBox?.id ?? '')
  const save = useSaveSnapshot(account, sourceBox?.id ?? '')
  const create = useCreateBox(account)
  const [name, setName] = useState('')
  const [ttl, setTtl] = useState<Ttl>('30m')

  const snapshot = source.mode === 'snapshot'
  const action = { fork, snapshot: save, restore: create }[source.mode]
  const value = name.trim()
  const valid = snapshot ? isSnapshotName(value) : isBoxName(value)
  // A box name may be left out; a snapshot needs one.
  const badName = value !== '' && !valid
  const ready = (valid || (!snapshot && value === '')) && !action.isPending
  const text = TEXT[source.mode]
  const made = (box: InstaboxBox) => {
    onClose()
    onMade(box)
  }

  const submit = () => {
    const box = { name: value, ttl_seconds: TTL_SECONDS[ttl] }
    if (source.mode === 'restore') {
      create.mutate(
        {
          ...box,
          snapshot_id: source.snapshot.id,
          confirm: source.confirm,
        },
        { onSuccess: made },
      )
      return
    }
    const confirm = !source.box.managed
    if (source.mode === 'fork') {
      fork.mutate({ ...box, confirm }, { onSuccess: made })
      return
    }
    save.mutate({ name: value, confirm }, { onSuccess: onClose })
  }

  const rule = t(snapshot ? 'copy.snapshotNameRule' : 'newBox.nameRule')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t(text.title, {
        name:
          source.mode === 'restore' ? source.snapshot.name : source.box.name,
      })}
      subtitle={t(text.subtitle)}
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (ready) submit()
        }}
      >
        <Field data-invalid={badName}>
          <FieldLabel>
            {t(snapshot ? 'newBox.name' : 'copy.optionalName')}
          </FieldLabel>
          <Input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          {badName ? (
            <FieldError>{rule}</FieldError>
          ) : (
            <FieldDescription>{rule}</FieldDescription>
          )}
        </Field>
        {snapshot ? null : (
          <div className="space-y-1.5">
            <p className="text-sm font-medium">{t('newBox.lifetime')}</p>
            <SegmentedControl
              aria-label={t('newBox.lifetime')}
              value={ttl}
              onValueChange={setTtl}
              options={TTLS.map((option) => ({
                value: option,
                label: t(`newBox.ttl.${option}`),
              }))}
            />
          </div>
        )}
        {needsCard(action.error) ? (
          <CardRequired />
        ) : action.error ? (
          <p role="alert" className="text-sm break-words text-destructive">
            {action.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={!ready}>
            {t(action.isPending ? text.pending : text.submit)}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: c5b37614c335
