export const CLASS_TITLE = {
  dangling_images: 'nodeCapacity:classes.dangling_images.title',
  build_cache: 'nodeCapacity:classes.build_cache.title',
  stopped_containers: 'nodeCapacity:classes.stopped_containers.title',
  rollback_images: 'nodeCapacity:classes.rollback_images.title',
  orphaned_volumes: 'nodeCapacity:classes.orphaned_volumes.title',
} as const

export const CLASS_HINT = {
  dangling_images: 'nodeCapacity:classes.dangling_images.hint',
  build_cache: 'nodeCapacity:classes.build_cache.hint',
  stopped_containers: 'nodeCapacity:classes.stopped_containers.hint',
  rollback_images: 'nodeCapacity:classes.rollback_images.hint',
  orphaned_volumes: 'nodeCapacity:classes.orphaned_volumes.hint',
} as const

export const METRIC_LABEL = {
  disk: 'nodeCapacity:metrics.disk',
  inodes: 'nodeCapacity:metrics.inodes',
  memory: 'nodeCapacity:metrics.memory',
  swap: 'nodeCapacity:metrics.swap',
} as const

export const FIELD_LABEL = {
  diskWarn: 'nodeCapacity:fields.diskWarn',
  diskCrit: 'nodeCapacity:fields.diskCrit',
  inodeWarn: 'nodeCapacity:fields.inodeWarn',
  inodeCrit: 'nodeCapacity:fields.inodeCrit',
  memWarn: 'nodeCapacity:fields.memWarn',
  memCrit: 'nodeCapacity:fields.memCrit',
  swapWarn: 'nodeCapacity:fields.swapWarn',
  swapCrit: 'nodeCapacity:fields.swapCrit',
} as const
