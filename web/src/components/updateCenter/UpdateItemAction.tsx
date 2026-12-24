import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { TemplateUpgradeConfirm } from '../apps/TemplateUpgradeConfirm'
import { useCheckImageUpdate } from '../../queries/imageAutoUpdate'
import {
  useApplyTemplateUpgrade,
  useTemplateUpgradePlan,
} from '../../queries/templateUpgrade'
import type { UpdateClassId, UpdateItem } from '../../queries/updateCenter'

function ImageApply({ item }: { item: UpdateItem }) {
  const { t } = useTranslation('updateCenter')
  const [open, setOpen] = useState(false)
  const apply = useCheckImageUpdate(item.id)
  return (
    <>
      <Button
        size="sm"
        aria-busy={apply.isPending}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('action.apply')}
        <span className="sr-only"> {item.name}</span>
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('action.confirmTitle', { name: item.name })}
        description={t('action.confirmBody')}
        confirmLabel={t('action.apply')}
        pendingLabel={t('action.applying')}
        pending={apply.isPending}
        error={apply.isError ? apply.error.message : null}
        onConfirm={() => {
          apply.mutate(
            { apply: true },
            {
              onSuccess: (result) => {
                setOpen(false)
                // The server answers with why it skipped, so show it as is.
                toast.add({ title: item.name, description: result.last_result })
              },
            },
          )
        }}
      />
    </>
  )
}

function TemplateApply({ item }: { item: UpdateItem }) {
  const { t } = useTranslation('updateCenter')
  const [open, setOpen] = useState(false)
  const plan = useTemplateUpgradePlan(item.id)
  const apply = useApplyTemplateUpgrade(item.id)
  return (
    <>
      <Button
        size="sm"
        variant={item.risk === 'low' ? 'default' : 'outline'}
        disabled={!plan.data}
        onClick={() => {
          apply.reset()
          setOpen(true)
        }}
      >
        {t(item.risk === 'low' ? 'action.apply' : 'action.preview')}
        <span className="sr-only"> {item.name}</span>
      </Button>
      {plan.isError ? (
        <p role="alert" className="mt-1 text-xs text-destructive">
          {t('action.planFailed', { message: plan.error.message })}{' '}
          <button
            type="button"
            className="rounded-sm font-medium underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            onClick={() => {
              void plan.refetch()
            }}
          >
            {t('error.retry')}
          </button>
        </p>
      ) : null}
      {open && plan.data ? (
        <TemplateUpgradeConfirm
          plan={plan.data}
          apply={apply}
          open={open}
          onOpenChange={setOpen}
        />
      ) : null}
    </>
  )
}

// High risk classes and anything the caller cannot apply only link to their preview.
export function UpdateItemAction({
  item,
  classId,
}: {
  item: UpdateItem
  classId: UpdateClassId
}) {
  const { t } = useTranslation('updateCenter')
  if (item.can_apply && classId === 'images') return <ImageApply item={item} />
  if (item.can_apply && classId === 'templates') {
    return <TemplateApply item={item} />
  }
  return (
    <Link
      to={item.link}
      className={buttonVariants({ size: 'sm', variant: 'outline' })}
    >
      {t('action.preview')}
      <span className="sr-only"> {item.name}</span>
    </Link>
  )
}
