import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type {
  ProjectStepChanges,
  ProjectValueChange,
} from '../../queries/projectServices'

const CHANGE_CHIP = 'max-w-40 truncate rounded-full bg-muted px-1.5 font-normal'

// Same repo on both sides: show only the tag, so the chip stays short.
function tagOf(ref: string): { repo: string; tag: string } {
  const i = ref.lastIndexOf(':')
  return i > ref.lastIndexOf('/') && i > 0
    ? { repo: ref.slice(0, i), tag: ref.slice(i + 1) }
    : { repo: ref, tag: '' }
}

function imageDelta(c: ProjectValueChange): {
  from: string
  to: string
} {
  const a = tagOf(c.from)
  const b = tagOf(c.to)
  return a.repo === b.repo && a.tag && b.tag
    ? { from: a.tag, to: b.tag }
    : { from: c.from, to: c.to }
}

// Env shows counts of key names only, values never reach the preview.
export function DeployChangeChips({
  changes,
}: {
  changes: ProjectStepChanges | undefined
}) {
  const t = useUntypedNamespaceT('projectServices')
  if (!changes) return null
  const items: { key: string; text: string }[] = []
  if (changes.image) {
    items.push({
      key: 'image',
      text: t('previewDetail_image', imageDelta(changes.image)),
    })
  }
  const env: [string, string[] | undefined][] = [
    ['envAdded', changes.env_added],
    ['envRemoved', changes.env_removed],
    ['envChanged', changes.env_changed],
  ]
  for (const [key, list] of env) {
    if (list && list.length > 0) {
      items.push({
        key,
        text: t(`previewDetail_${key}`, { count: list.length }),
      })
    }
  }
  if (changes.ports) {
    items.push({
      key: 'ports',
      text: t('previewDetail_ports', { to: changes.ports.to }),
    })
  }
  return (
    <>
      {items.map((i) => (
        <span key={i.key} title={i.text} className={CHANGE_CHIP}>
          {i.text}
        </span>
      ))}
    </>
  )
}

// ref: 987fb892a318
