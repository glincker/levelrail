import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import {
  effectiveAccessQueryOptions,
  type EffectiveSubjectKind,
} from '../../queries/effectiveAccess'
import { EffectiveAccessDialog } from './EffectiveAccessDialog'

// The probe runs on first open; a 403 hides the action since the caller may not inspect this subject.
export function ViewAccessAction({
  kind,
  id,
  name,
}: {
  kind: EffectiveSubjectKind
  id: string
  name: string
}) {
  const { t } = useTranslation('teams')
  const [open, setOpen] = useState(false)
  const q = useQuery(effectiveAccessQueryOptions(kind, id, open))
  const denied = q.error instanceof ApiError && q.error.status === 403
  if (denied) return null
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-label={t('access.action', { name })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('access.button')}
      </Button>
      {open ? (
        <EffectiveAccessDialog
          open
          onOpenChange={setOpen}
          name={name}
          data={q.data}
          loading={q.isPending}
          error={q.error?.message}
        />
      ) : null}
    </>
  )
}

// ref: cfbb12e3f941
