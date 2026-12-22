import type { ReactNode, RefObject } from 'react'
import { ModalShell, type ModalShellSize } from '@/components/ui/modal-shell'
import { DEFAULT_DIALOG_PARAM } from '../../lib/urlDialog'
import { useUrlDialog } from './useUrlDialog'

export interface UrlDialogProps {
  /** Search param that carries the dialog value, default `connect`. */
  param?: string
  /** The value of `param` that opens this dialog. */
  value: string
  /** Extra params owned by the dialog, removed again on close. */
  ownedParams?: readonly string[]
  title: ReactNode
  description?: ReactNode
  /** Element focus returns to on close, usually the opening button. */
  returnFocusRef?: RefObject<HTMLElement | null>
  size?: ModalShellSize
  /** Left column (provider card, steps) beside the form from md up. */
  aside?: ReactNode
  children: ReactNode
}

export function UrlDialog({
  param = DEFAULT_DIALOG_PARAM,
  value,
  ownedParams = [],
  title,
  description,
  returnFocusRef,
  size = 'lg',
  aside,
  children,
}: UrlDialogProps) {
  const { isOpen, close } = useUrlDialog(value, param, ownedParams)
  return (
    <ModalShell
      open={isOpen}
      onOpenChange={(next) => {
        if (!next) close()
      }}
      size={size}
      title={title}
      subtitle={description}
      aside={aside}
      finalFocus={returnFocusRef}
    >
      {children}
    </ModalShell>
  )
}
