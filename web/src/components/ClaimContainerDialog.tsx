import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useAdoptDiscovery, useRecordInPlace } from '../queries/adoptDiscovery'

function ClaimBody({
  containerName,
  onClose,
}: {
  containerName: string
  onClose: () => void
}) {
  const { t } = useTranslation('migrate')
  const { t: tx } = useTranslation('externalApps')
  const navigate = useNavigate()
  const discovery = useAdoptDiscovery()
  const record = useRecordInPlace()
  const stack = discovery.data?.candidates.find((c) =>
    c.containers.some((x) => x.name.replace(/^\//, '') === containerName),
  )

  function submit() {
    record.mutate(stack?.id ?? containerName, {
      onSuccess: (res) => {
        onClose()
        const kept = res.plan.records[0]?.name ?? containerName
        void navigate({ to: '/external-apps/$name', params: { name: kept } })
        toast.add({
          title: t('inPlace.done', { name: containerName }),
          type: 'success',
        })
      },
    })
  }

  return (
    <div className="space-y-4 text-sm">
      <p>{tx('explain')}</p>
      {record.error ? (
        <Banner variant="critical" title={record.error.message} />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('inPlace.cancel')}
        </Button>
        <Button
          type="button"
          disabled={discovery.isPending || record.isPending}
          onClick={submit}
        >
          {t('inPlace.record')}
        </Button>
      </ModalFooter>
    </div>
  )
}

export function ClaimContainerDialog({
  containerName,
  open,
  onOpenChange,
}: {
  containerName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('migrate')
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('inPlace.dialogTitle', { name: containerName })}
    >
      {open ? (
        <ClaimBody
          containerName={containerName}
          onClose={() => {
            onOpenChange(false)
          }}
        />
      ) : null}
    </ModalShell>
  )
}
