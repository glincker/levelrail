import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { portKey, upsertChoice } from '../lib/composeChoices'
import { isHeld } from '../lib/heldAction'
import {
  useComposeChoices,
  useSetComposeChoices,
} from '../queries/composeStack'
import type { PortChoice } from '../types/composeChoices'
import { ComposeUnansweredPorts } from './ComposeUnansweredPorts'
import { ComposePortChoiceRow } from './ComposePortChoiceRow'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'

function ChoicesForm({
  appId,
  stored,
  onDone,
}: {
  appId: string
  stored: PortChoice[]
  onDone: () => void
}) {
  const { t } = useTranslation('compose')
  const [changes, setChanges] = useState<PortChoice[]>([])
  const save = useSetComposeChoices(appId)
  const local = new Map(changes.map((c) => [portKey(c), c]))

  const change = (next: PortChoice) => {
    setChanges((prev) => upsertChoice(prev, next))
    if (save.isError) save.reset()
  }
  const toggle = (next: PortChoice) => {
    if (!local.has(portKey(next))) return change(next)
    setChanges((prev) => prev.filter((c) => portKey(c) !== portKey(next)))
  }

  return (
    <div className="grid gap-3">
      {stored.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('choices.noneSaved')}
        </p>
      ) : (
        <ul aria-label={t('choices.portsLabel')} className="grid gap-2">
          {stored.map((choice) => (
            <ComposePortChoiceRow
              key={portKey(choice)}
              entry={{
                suggestion: choice,
                choice: local.get(portKey(choice)) ?? choice,
              }}
              onChoice={change}
            />
          ))}
        </ul>
      )}
      <ComposeUnansweredPorts
        appId={appId}
        stored={stored}
        selected={local}
        onToggle={toggle}
      />
      {isHeld(save.error) ? (
        <PendingApprovalNotice />
      ) : save.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <ModalFooter status={t('choices.saveHint')}>
        <Button
          type="button"
          disabled={changes.length === 0 || save.isPending}
          onClick={() => {
            save.mutate(changes, {
              onSuccess: () => {
                toast.add({ title: t('choices.saved'), type: 'success' })
                onDone()
              },
            })
          }}
        >
          {t('choices.save')}
        </Button>
      </ModalFooter>
    </div>
  )
}

export function ComposeChoicesDialog({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const [open, setOpen] = useState(false)
  const stored = useComposeChoices(appId, open)

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('choices.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={t('choices.title')}
        subtitle={t('choices.description')}
      >
        {stored.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {stored.error.message}
          </p>
        ) : stored.data ? (
          <ChoicesForm
            appId={appId}
            stored={stored.data}
            onDone={() => {
              setOpen(false)
            }}
          />
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {t('rollbackDiff.loading')}
          </p>
        )}
      </ModalShell>
    </>
  )
}

// ref: e127ab0dbff0
