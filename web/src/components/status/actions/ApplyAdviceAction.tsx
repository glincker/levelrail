import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApplyFindingDialog } from '@/components/resourceAdvisor/ApplyFindingDialog'
import { useAdvisorFindings } from '@/queries/resourceAdvisor'
import type { FixActionProps } from './shared'

export function ApplyAdviceAction({ feed }: FixActionProps) {
  const { t } = useTranslation('resourceAdvisor')
  const { data } = useAdvisorFindings()
  const [open, setOpen] = useState(false)
  // A single finding's row id ends in its id; the summary row matches none.
  const finding = data?.findings.find((f) => feed.id.endsWith(`:${f.id}`))
  if (!finding?.can_apply) return null

  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('finding.apply')}
      </Button>
      <ApplyFindingDialog
        finding={finding}
        open={open}
        onOpenChange={setOpen}
      />
    </>
  )
}

// ref: 830d28501608
