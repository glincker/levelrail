import type { TFunction } from 'i18next'
import type { InterruptedItem } from '../../queries/interruptedWork'

type T = TFunction<'interruptedWork'>

const VOLUME_STEP = 'move_volume:'

function stepText(t: T, step = ''): string {
  if (step.startsWith(VOLUME_STEP)) {
    return t('step.copy', { volume: step.slice(VOLUME_STEP.length) })
  }
  if (step === 'stop_app') return t('step.stop')
  if (step === 'update_placement' || step === 'resume_app') {
    return t('step.copied')
  }
  return t('step.other')
}

/** What was cut off, and where the complete files are. */
export function whatHappened(t: T, item: InterruptedItem): string {
  // Server names are left out for people who may not see them, and the server words it without them.
  const unnamed =
    item.kind === 'move'
      ? !item.to_node
      : item.state === 'not_checked' && !item.from_node
  if (unnamed) return item.summary
  const values = {
    app: item.app,
    volume: item.volume ?? '',
    from: item.from_node ?? '',
    to: item.to_node ?? '',
    copy: item.copy_volume ?? '',
    copies: (item.other_copies ?? []).join(', '),
    step: stepText(t, item.step),
  }
  const happened =
    item.kind === 'move'
      ? t('happened.move', values)
      : t('happened.restore', values)
  const files = t(`state.${item.state}`, {
    ...values,
    defaultValue: item.summary,
  })
  const before = item.was_stopped ? ` ${t('wasStopped')}` : ''
  return `${happened} ${files}${before}`
}

// ref: 33ba2f3cfae2
