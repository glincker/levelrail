import type { QueryClient } from '@tanstack/react-query'
import { toast, toastAction } from '@/components/ui/toast'
import i18n from '@/i18n'
import { appKeys, restartApp } from '../queries/apps'

export async function restartForServices(
  queryClient: QueryClient | undefined,
  appName: string,
): Promise<void> {
  try {
    const updated = await restartApp(appName)
    queryClient?.setQueryData(appKeys.detail(appName), updated)
    toast.add({
      title: i18n.t('backing.restarted', { ns: 'appServices', app: appName }),
      type: 'success',
    })
  } catch (error) {
    toast.add({
      title: i18n.t('restartFailed', { ns: 'appServices' }),
      description: error instanceof Error ? error.message : '',
      type: 'error',
    })
  }
}

// Connection variables are read when the container is created, so offer a restart.
export async function offerRestart(
  queryClient: QueryClient | undefined,
  appName: string,
  title: string,
  description?: string,
): Promise<void> {
  await i18n.loadNamespaces('appServices')
  const id = toast.add({
    title,
    description: [
      description,
      i18n.t('backing.restartHint', { ns: 'appServices' }),
    ]
      .filter(Boolean)
      .join(' '),
    type: 'success',
    timeout: 0,
    actionProps: toastAction(
      i18n.t('backing.restartNow', { ns: 'appServices' }),
      () => {
        toast.close(id)
        void restartForServices(queryClient, appName)
      },
    ),
  })
}

// ref: 1a11c3b5db36
