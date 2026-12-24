import { useState, type FormEvent } from 'react'
import {
  FolderGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { ConfirmDialog } from '../ui/confirm-dialog'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { EmptyState } from '../ui/empty-state'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { toast } from '../ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  groupOf,
  useCreateProjectGroup,
  useDeleteProjectGroup,
  useProjectGroups,
  useRenameProjectGroup,
  useSetProjectGroupMembers,
  type ProjectGroup,
  type ProjectGroupMember,
} from '../../queries/projectGroups'
import { useWallTopology } from '../projectWall/wallTopology'
import { TruncatedText } from '@/components/ui/TruncatedText'

const NONE = ''

// 409 and 422 messages come from the server (name taken, cap reached, unknown resource).
function reportError(e: Error) {
  toast.add({ title: e.message, type: 'error' })
}

function GroupRow({
  group,
  projectId,
}: {
  group: ProjectGroup
  projectId: string
}) {
  const t = useUntypedNamespaceT('canvas')
  const rename = useRenameProjectGroup(projectId)
  const remove = useDeleteProjectGroup(projectId)
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(group.name)
  const [confirm, setConfirm] = useState(false)

  function submit(e: FormEvent) {
    e.preventDefault()
    const next = name.trim()
    if (!next || next === group.name) {
      setEditing(false)
      return
    }
    rename.mutate(
      { id: group.id, name: next },
      { onSuccess: () => setEditing(false), onError: reportError },
    )
  }

  return (
    <li className="flex items-center gap-2 text-sm">
      <FolderGlassIcon aria-hidden="true" className="size-4 shrink-0" />
      {editing ? (
        <form onSubmit={submit} className="flex min-w-0 flex-1 gap-1">
          <Input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-label={t('wall.groups.nameLabel')}
            className="h-8"
          />
          <Button size="sm" type="submit" disabled={rename.isPending}>
            {t('wall.groups.save')}
          </Button>
        </form>
      ) : (
        <>
          <TruncatedText
            as="span"
            text={group.name}
            className="min-w-0 flex-1 truncate font-medium"
          />
          <span className="text-xs text-muted-foreground">
            {t('wall.groups.count', { count: group.members.length })}
          </span>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t('wall.groups.rename', { name: group.name })}
            onClick={() => {
              setName(group.name)
              setEditing(true)
            }}
          >
            <PencilGlassIcon aria-hidden="true" className="size-4" />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t('wall.groups.delete', { name: group.name })}
            onClick={() => setConfirm(true)}
          >
            <TrashGlassIcon aria-hidden="true" className="size-4" />
          </Button>
        </>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('wall.groups.deleteTitle', { name: group.name })}
        description={t('wall.groups.deleteBody')}
        confirmLabel={t('wall.groups.deleteConfirm')}
        tone="destructive"
        pending={remove.isPending}
        onConfirm={() =>
          remove.mutate(group.id, {
            onSuccess: () => setConfirm(false),
            onError: reportError,
          })
        }
      />
    </li>
  )
}

function ResourceRow({
  member,
  groups,
  projectId,
}: {
  member: ProjectGroupMember
  groups: ProjectGroup[]
  projectId: string
}) {
  const t = useUntypedNamespaceT('canvas')
  const setMembers = useSetProjectGroupMembers(projectId)
  const current = groupOf(groups, member)

  function move(targetId: string) {
    // Unassign by rewriting the old group without the resource; assign by
    // appending to the target, the server pulls it out of any other group.
    if (targetId === NONE) {
      if (!current) return
      setMembers.mutate(
        {
          id: current.id,
          members: current.members.filter(
            (m) => !(m.kind === member.kind && m.name === member.name),
          ),
        },
        { onError: reportError },
      )
      return
    }
    const target = groups.find((g) => g.id === targetId)
    if (!target) return
    setMembers.mutate(
      { id: target.id, members: [...target.members, member] },
      { onError: reportError },
    )
  }

  return (
    <li className="flex items-center gap-2 text-sm">
      <TruncatedText
        as="span"
        text={member.name}
        className="min-w-0 flex-1 truncate"
      />
      <span className="text-xs text-muted-foreground">
        {t(`wall.groups.kind.${member.kind}`)}
      </span>
      <NativeSelect
        aria-label={t('wall.groups.assign', { name: member.name })}
        value={current?.id ?? NONE}
        disabled={setMembers.isPending}
        onChange={(e) => move(e.target.value)}
        className="h-8 w-36"
      >
        <option value={NONE}>{t('wall.groups.ungrouped')}</option>
        {groups.map((g) => (
          <option key={g.id} value={g.id}>
            {g.name}
          </option>
        ))}
      </NativeSelect>
    </li>
  )
}

export function ProjectGroupsDialog({
  projectId,
  projectName,
}: {
  projectId: string
  projectName: string
}) {
  const t = useUntypedNamespaceT('canvas')
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const groups = useProjectGroups(projectId, open)
  const topo = useWallTopology(projectId, open)
  const create = useCreateProjectGroup(projectId)
  const list = groups.data ?? []
  const resources: ProjectGroupMember[] = (topo.data?.nodes ?? [])
    .filter((n) => n.kind === 'app' || n.kind === 'database')
    .map((n) => ({ kind: n.kind as 'app' | 'database', name: n.label }))

  function submit(e: FormEvent) {
    e.preventDefault()
    const next = name.trim()
    if (!next) return
    create.mutate(next, {
      onSuccess: () => setName(''),
      onError: reportError,
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger
          render={
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label={t('wall.groups.manage', { name: projectName })}
              title={t('wall.groups.manage', { name: projectName })}
            />
          }
        >
          <FolderGlassIcon aria-hidden="true" className="size-4" />
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('wall.groups.title', { name: projectName })}
          </DialogTitle>
          <DialogDescription>{t('wall.groups.description')}</DialogDescription>
        </ModalHeader>
        <form onSubmit={submit} className="flex gap-2">
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-label={t('wall.groups.nameLabel')}
            placeholder={t('wall.groups.namePlaceholder')}
            className="h-8"
          />
          <Button
            size="sm"
            type="submit"
            disabled={create.isPending || name.trim() === ''}
          >
            {t('wall.groups.create')}
          </Button>
        </form>
        {groups.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {groups.error.message}
          </p>
        ) : list.length === 0 && !groups.isLoading ? (
          <EmptyState
            icon={<FolderGlassIcon className="size-6" />}
            title={t('wall.groups.empty.title')}
            description={t('wall.groups.empty.description')}
          />
        ) : (
          <ul aria-label={t('wall.groups.listLabel')} className="space-y-2">
            {list.map((g) => (
              <GroupRow key={g.id} group={g} projectId={projectId} />
            ))}
          </ul>
        )}
        {list.length > 0 && resources.length > 0 ? (
          <ul
            aria-label={t('wall.groups.resourcesLabel')}
            className="max-h-56 space-y-2 overflow-y-auto border-t border-border pt-3"
          >
            {resources.map((m) => (
              <ResourceRow
                key={`${m.kind}/${m.name}`}
                member={m}
                groups={list}
                projectId={projectId}
              />
            ))}
          </ul>
        ) : null}
      </div>
    </ModalShell>
  )
}

// ref: 663fb5b92e3a
