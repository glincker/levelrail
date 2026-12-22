import { TONE } from '@/components/kit/tone'
import { statusLook } from '../../lib/deliveryStatus'
import { SpinIcon } from '@/components/ui/levelrail-loader'

// The label is rendered by the caller so the colour is never the only signal.
export function StatusIcon({
  status,
  className = 'size-4',
}: {
  status: string
  className?: string
}) {
  const look = statusLook(status)
  const Icon = look.icon
  return (
    <SpinIcon
      icon={Icon}
      aria-hidden="true"
      className={`${className} ${TONE[look.tone].text} ${look.spin ? 'lr-spin' : ''}`}
    />
  )
}
