import { useTranslation } from 'react-i18next'
import { LockGlassIcon, LockOpenGlassIcon } from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { usePublishLock, usePublishLockActions } from '../queries/publishLock'
import type { ActionMenuItem } from './kit'

// usePublishLockMenuItem is the app menu entry: lock or unlock publishing.
export function usePublishLockMenuItem(appName: string): ActionMenuItem | null {
  const { t } = useTranslation('deploySafety')
  const { data } = usePublishLock(appName)
  const { lock, unlock } = usePublishLockActions(appName)
  if (!data) {
    return null
  }
  const onError = (error: Error) =>
    toast.add({
      title: t('publishLock.error'),
      description: error.message,
      type: 'error',
    })
  return {
    id: 'publish-lock',
    label: data.locked ? t('publishLock.unlock') : t('publishLock.lock'),
    icon: data.locked ? (
      <LockOpenGlassIcon size="1.4em" />
    ) : (
      <LockGlassIcon size="1.4em" />
    ),
    disabled: lock.isPending || unlock.isPending,
    onSelect: () => {
      if (data.locked) unlock.mutate(undefined, { onError })
      else lock.mutate('', { onError })
    },
  }
}

// ref: 6574984038b9
