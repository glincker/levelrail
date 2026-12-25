import type { ComponentType } from 'react'
import { flushSync } from 'react-dom'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  ArrowRightGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

export interface TileControlsProps {
  name: string
  hidden: boolean
  canMoveBack: boolean
  canMoveForward: boolean
  onMove: (delta: -1 | 1) => void
  onToggleHidden: () => void
}

export default function TileControls(props: Readonly<TileControlsProps>) {
  const { t } = useTranslation('launch')
  const { name, hidden } = props
  const move = (
    delta: -1 | 1,
    enabled: boolean,
    label: string,
    Icon: ComponentType<{ className?: string }>,
  ) => (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="size-10 aria-disabled:opacity-40"
      aria-label={label}
      // Not disabled: a disabled button would drop keyboard focus at the end of the list.
      aria-disabled={!enabled}
      onClick={(e) => {
        if (!enabled) return
        const button = e.currentTarget
        flushSync(() => {
          props.onMove(delta)
        })
        // Moving the tile in the page takes focus off its button.
        button.focus()
      }}
    >
      <Icon className="size-5" />
    </Button>
  )
  const visibility = t(hidden ? 'showApp' : 'hideApp', { name })
  return (
    <span className="flex shrink-0 items-center">
      {move(-1, props.canMoveBack, t('moveBack', { name }), ArrowLeftGlassIcon)}
      {move(
        1,
        props.canMoveForward,
        t('moveForward', { name }),
        ArrowRightGlassIcon,
      )}
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="size-10"
        aria-label={visibility}
        title={visibility}
        onClick={props.onToggleHidden}
      >
        {hidden ? (
          <EyeOffGlassIcon className="size-5" />
        ) : (
          <EyeGlassIcon className="size-5" />
        )}
      </Button>
    </span>
  )
}
