import { use, useLayoutEffect } from 'react'
import { noticeId, type NoticeSpec } from './bannerRegistry'
import { NoticeContext } from './noticeStore'
import { NoticeRow } from './NoticeRow'

/** The only way into the shell's banner slot. Outside a slot it draws itself in full. */
export function ShellNotice(spec: NoticeSpec) {
  const store = use(NoticeContext)
  const id = noticeId(spec)
  // No dependency list: the slot has to show what the source rendered last.
  useLayoutEffect(() => {
    store?.set(id, spec)
  })
  useLayoutEffect(() => () => store?.remove(id), [store, id])
  return store ? null : <NoticeRow spec={spec} layout="alone" />
}

// ref: cb3704011a12
