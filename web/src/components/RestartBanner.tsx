import { useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { Button } from '@/components/ui/button'
import {
  applyProbe,
  backoffDelay,
  beginRestart,
  clearRestart,
  useRestartState,
} from '../lib/restartTracker'
import { fetchSystemRestart } from '../queries/systemRestart'
import { SpinIcon } from '@/components/ui/levelrail-loader'

const PROBE_TIMEOUT_MS = 3_000
const BACK_LINGER_MS = 4_000

// Shows the persisted restart state on every page and polls until a new
// process (new boot id) answers. State lives in sessionStorage, so a
// reload mid-restart resumes the same banner instead of losing it.
export function RestartBanner() {
  const { t } = useTranslation('common')
  const queryClient = useQueryClient()
  const state = useRestartState()
  const phase = state?.phase

  useEffect(() => {
    if (phase !== 'restarting') return
    const ac = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    let attempt = 0
    const tick = async () => {
      const probeAbort = new AbortController()
      const kill = setTimeout(() => probeAbort.abort(), PROBE_TIMEOUT_MS)
      try {
        const info = await fetchSystemRestart(probeAbort.signal)
        applyProbe({ ok: true, bootId: info.boot_id })
      } catch {
        if (!ac.signal.aborted) applyProbe({ ok: false })
      } finally {
        clearTimeout(kill)
      }
      if (ac.signal.aborted) return
      attempt += 1
      timer = setTimeout(() => void tick(), backoffDelay(attempt))
    }
    void tick()
    return () => {
      ac.abort()
      if (timer) clearTimeout(timer)
    }
  }, [phase])

  useEffect(() => {
    if (phase !== 'back') return
    void queryClient.invalidateQueries()
    const id = setTimeout(clearRestart, BACK_LINGER_MS)
    return () => clearTimeout(id)
  }, [phase, queryClient])

  if (!state) return null

  if (state.phase === 'back') {
    return (
      <ShellNotice
        kind="restart"
        tone="success"
        icon={<CircleCheckGlassIcon />}
        text={t('controlPlaneRestart.back')}
      />
    )
  }

  if (state.phase === 'timeout') {
    return (
      <ShellNotice
        kind="restart"
        tone="danger"
        icon={<TriangleAlertGlassIcon />}
        text={t('controlPlaneRestart.timeout')}
        dismissLabel={t('controlPlaneRestart.dismiss')}
        onDismiss={clearRestart}
        action={
          <Button
            size="sm"
            variant="outline"
            className="shrink-0"
            onClick={() => beginRestart(state.oldBootId)}
          >
            {t('controlPlaneRestart.keepWaiting')}
          </Button>
        }
      />
    )
  }

  return (
    <ShellNotice
      kind="restart"
      tone="info"
      icon={<SpinIcon icon={RefreshCwGlassIcon} className="size-5 lr-spin" />}
      text={
        state.sawDown
          ? t('controlPlaneRestart.waiting')
          : t('controlPlaneRestart.stopping')
      }
    />
  )
}
