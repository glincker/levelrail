import { useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { arrangeNotices, isUrgent, noticeId } from './banners/bannerRegistry'
import { createNoticeStore, NoticeContext } from './banners/noticeStore'
import { NoticePopover, NoticeRow } from './banners/NoticeRow'

/**
 * The shell's one banner slot. Children are sources that register through
 * ShellNotice; the slot shows the most urgent one or two and lists the rest.
 */
export function BannerStack({ children }: Readonly<{ children: ReactNode }>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const [store] = useState(createNoticeStore)
  const notices = useSyncExternalStore(store.subscribe, store.get, store.get)
  const region = useRef<HTMLElement>(null)
  const { shown, rest } = arrangeNotices([...notices.values()])

  // Announce what newly took a row. Later changes to its text, such as a countdown, stay quiet.
  const ids = shown.map(noticeId)
  const key = ids.join('\n')
  const [heard, setHeard] = useState({ key: '', polite: '', assertive: '' })
  if (heard.key !== key) {
    const before = heard.key.split('\n')
    const fresh = shown.filter((s) => !before.includes(noticeId(s)))
    const say = (urgent: boolean) =>
      fresh
        .filter((s) => isUrgent(s.kind) === urgent)
        .map((s) => s.text)
        .join('. ')
    setHeard({ key, polite: say(false), assertive: say(true) })
  }

  // The pressed button leaves with its notice, so keep keyboard focus in the slot.
  const refocus = () => region.current?.focus()

  const more = t('shell.banner.more', { count: rest.length })
  const list =
    rest.length > 0 ? (
      <NoticePopover
        label={more}
        trigger={
          <span className="tabular-nums">
            <span className="sm:hidden">{`+${String(rest.length)}`}</span>
            <span className="max-sm:hidden">{more}</span>
          </span>
        }
      >
        <ul className="space-y-2">
          {rest.map((s) => (
            <li key={noticeId(s)}>
              <NoticeRow spec={s} layout="item" />
            </li>
          ))}
        </ul>
      </NoticePopover>
    ) : null

  return (
    <NoticeContext value={store}>
      {shown.length > 0 ? (
        <section
          ref={region}
          tabIndex={-1}
          aria-label={t('shell.banner.region')}
          className="flex shrink-0 flex-col gap-2 px-4 pt-2 outline-none max-sm:px-3 md:px-6"
        >
          {shown.map((s, i) => (
            <NoticeRow
              key={noticeId(s)}
              spec={s}
              layout="row"
              trailing={i === shown.length - 1 ? list : null}
              onDismissed={refocus}
            />
          ))}
        </section>
      ) : null}
      <div className="sr-only" aria-live="polite">
        {heard.polite}
      </div>
      <div className="sr-only" aria-live="assertive">
        {heard.assertive}
      </div>
      {children}
    </NoticeContext>
  )
}
