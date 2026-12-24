import { useCallback, useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { EyeGlassIcon, EyeOffGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useStepUpGate } from '../../../hooks/useStepUpGate'
import {
  credentialsStepUpScope,
  revealDatabasePassword,
} from '../../../queries/databaseCredentials'
import { StepUpDialog } from '../../env/StepUpDialog'

const HIDE_AFTER_MS = 30_000

// The password lives only in the caller's state and is cleared on a timer.
export function PasswordReveal({
  databaseName,
  password,
  onChange,
}: Readonly<{
  databaseName: string
  password: string | null
  onChange: (password: string | null) => void
}>) {
  const { t } = useTranslation('dbDaily')
  const timer = useRef<number | null>(null)
  const clear = useCallback(() => {
    if (timer.current !== null) window.clearTimeout(timer.current)
    timer.current = null
  }, [])
  useEffect(() => clear, [clear])

  const onError = useCallback(
    (e: unknown) => {
      toast.add({
        title: e instanceof Error ? e.message : t('reveal.failed'),
        type: 'error',
      })
    },
    [t],
  )
  const gate = useStepUpGate(onError)

  const toggle = () => {
    clear()
    if (password !== null) {
      onChange(null)
      return
    }
    void gate.guard(credentialsStepUpScope(databaseName), async () => {
      onChange(await revealDatabasePassword(databaseName))
      timer.current = window.setTimeout(() => onChange(null), HIDE_AFTER_MS)
    })
  }

  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        aria-pressed={password !== null}
        onClick={toggle}
      >
        {password !== null ? (
          <EyeOffGlassIcon size="1.4em" aria-hidden="true" />
        ) : (
          <EyeGlassIcon size="1.4em" aria-hidden="true" />
        )}
        {password !== null ? t('reveal.hide') : t('reveal.show')}
      </Button>
      {gate.pending ? (
        <StepUpDialog
          scope={gate.pending.scope}
          onVerified={() => {
            void gate.onVerified()
          }}
          onCancel={gate.cancel}
        />
      ) : null}
    </>
  )
}

// ref: 6276278c208a
