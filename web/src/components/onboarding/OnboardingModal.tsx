import type { MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'
import { useSetOnboarding, useMeOnboarding } from '../../queries/meOnboarding'
import { OnboardingFlow } from './OnboardingFlow'

/** OnboardingModal is the full-screen first-run flow; closing snoozes it, and a link out of the last step completes it. */
export function OnboardingModal({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('onboarding')
  const { data } = useMeOnboarding()
  const set = useSetOnboarding()

  const save = async (done: boolean) => {
    const state = data?.state
    if (state === 'completed' || state === 'dismissed') return
    if (!done) {
      if (state !== 'snoozed') await set.mutateAsync({ state: 'snoozed' })
      return
    }
    // The server only completes a flow that is in progress.
    if (state !== 'in_progress') {
      await set.mutateAsync({ state: 'in_progress' })
    }
    await set.mutateAsync({ state: 'completed' })
  }
  const leave = (done = false) => {
    // A failed save only means the flow offers itself again.
    save(done).catch(() => undefined)
    onClose()
  }
  const onClickCapture = (e: MouseEvent<HTMLDivElement>) => {
    const a = (e.target as Element).closest('a[href^="/"]')
    if (a && a.getAttribute('target') !== '_blank') {
      leave(a.closest('[data-last-step]') !== null)
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) leave()
      }}
      size="xl"
      title={t('page.title')}
      subtitle={t('page.description')}
      className="h-[calc(100dvh-2rem)] max-w-[calc(100vw-2rem)]"
    >
      <div onClickCapture={onClickCapture}>
        <OnboardingFlow onLeave={onClose} />
      </div>
    </ModalShell>
  )
}

// ref: d612c60f281d
