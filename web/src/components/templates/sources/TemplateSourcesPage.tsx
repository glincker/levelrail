import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  GitBranchGlassIcon,
  PlusGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../../queries/runtimeSettings'
import {
  TEMPLATE_SOURCES_SETTING,
  useTemplateSources,
} from '../../../queries/templateSources'
import { AddTemplateSourceDialog } from './AddTemplateSourceDialog'
import { TemplateSourceCard } from './TemplateSourceCard'

export default function TemplateSourcesPage() {
  const { t } = useTranslation('templateSources')
  const { role, can } = useAbilities()
  const isRoot = can('root')
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      helpPath="/templates-and-registry"
    >
      {role === null ? (
        <ListSkeleton />
      ) : isRoot ? (
        <Sources />
      ) : (
        <EmptyState
          kind="permission"
          icon={<ShieldAlertGlassIcon className="size-5" />}
          title={t('permission.title')}
          description={t('permission.description')}
        />
      )}
    </PageTemplate>
  )
}

function Sources() {
  const { t } = useTranslation('templateSources')
  const [adding, setAdding] = useState(false)
  const sources = useTemplateSources(true)
  const settings = useRuntimeSettings([TEMPLATE_SOURCES_SETTING])
  const setting = settings.data?.settings.find(
    (s) => s.key === TEMPLATE_SOURCES_SETTING,
  )
  const enabled = setting?.value === true

  if (sources.isPending || settings.isPending) return <ListSkeleton />
  const failed = sources.error ?? settings.error
  if (failed) {
    return (
      <EmptyState
        kind="error"
        icon={<ShieldAlertGlassIcon className="size-5" />}
        title={t('loadError')}
        description={failed.message}
        action={
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              void sources.refetch()
              void settings.refetch()
            }}
          >
            {t('retry')}
          </Button>
        }
      />
    )
  }

  const rows = sources.data ?? []
  const addButton = (
    <Button size="sm" writeAction onClick={() => setAdding(true)}>
      <PlusGlassIcon size="1.4em" />
      {t('add.open')}
    </Button>
  )
  return (
    <div className="space-y-4">
      {enabled ? null : <TurnOn />}
      {rows.length > 0 ? (
        <>
          {enabled ? <div className="flex justify-end">{addButton}</div> : null}
          {rows.map((s) => (
            <TemplateSourceCard key={s.name} source={s} enabled={enabled} />
          ))}
        </>
      ) : enabled ? (
        <EmptyState
          kind="first-run"
          icon={<GitBranchGlassIcon className="size-5" />}
          title={t('empty.title')}
          description={t('empty.description')}
          action={addButton}
        />
      ) : null}
      {adding ? (
        <AddTemplateSourceDialog onClose={() => setAdding(false)} />
      ) : null}
    </div>
  )
}

function TurnOn() {
  const { t } = useTranslation('templateSources')
  const [confirming, setConfirming] = useState(false)
  const save = useSetRuntimeSetting()
  return (
    <>
      <EmptyState
        kind="permission"
        icon={<ShieldAlertGlassIcon className="size-5" />}
        title={t('off.title')}
        description={t('off.description')}
        action={
          <Button size="sm" writeAction onClick={() => setConfirming(true)}>
            {t('off.action')}
          </Button>
        }
      />
      <ConfirmDialog
        open={confirming}
        onOpenChange={(open) => {
          setConfirming(open)
          if (!open) save.reset()
        }}
        title={t('off.confirmTitle')}
        description={t('off.confirmDescription')}
        confirmLabel={t('off.action')}
        focusCancel
        pending={save.isPending}
        error={save.error?.message}
        onConfirm={() => {
          save.mutate(
            {
              key: TEMPLATE_SOURCES_SETTING,
              value: true,
              confirmWeakening: true,
            },
            {
              onSuccess: () => {
                setConfirming(false)
                toast.add({ type: 'success', title: t('off.done') })
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: 225e42c25ff7
