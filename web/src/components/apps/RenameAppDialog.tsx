import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { apiRequest } from '../../lib/apiRequest'

interface RenamePlan {
  possible: boolean
  problems: string[]
  items: { kind: string; name?: string; action: string; detail?: string }[]
}

export function RenameAppDialog({
  appName,
  open,
  onOpenChange,
}: {
  appName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('hostFixes')
  const [to, setTo] = useState('')
  const plan = useMutation({
    mutationFn: () =>
      apiRequest<RenamePlan>(
        `/api/v1/apps/${encodeURIComponent(appName)}/rename-plan?to=${encodeURIComponent(to)}`,
        { fallbackMessage: t('rename.failed') },
      ),
  })
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      title={t('rename.title')}
      subtitle={t('rename.hint')}
      size="md"
    >
      <div className="space-y-3 text-sm">
        <Input
          aria-label={t('rename.newName')}
          placeholder={t('rename.newName')}
          value={to}
          onChange={(e) => setTo(e.target.value)}
        />
        {plan.error ? <ApiErrorAlert error={plan.error} /> : null}
        {plan.data ? (
          <>
            {plan.data.problems.map((p) => (
              <p key={p} className="text-destructive">
                {p}
              </p>
            ))}
            <ul className="space-y-1 text-muted-foreground">
              {plan.data.items.map((i) => (
                <li
                  key={`${i.kind}-${i.name ?? ''}-${i.detail ?? ''}`}
                  className="break-words"
                >
                  <span className="font-medium text-foreground">
                    {t(`rename.action.${i.action}`)}
                  </span>{' '}
                  {i.name} {i.detail}
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          size="sm"
          disabled={!to || plan.isPending}
          onClick={() => plan.mutate()}
        >
          {t('rename.preview')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: cda35db966f6
