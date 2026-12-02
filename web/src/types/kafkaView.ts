// Mirrors GET /api/v1/apps/{name}/kafka (internal/api/app_kafka.go).
export interface KafkaPartition {
  id: number
  leader: number
  replicas: number[]
  in_sync_replicas: number[]
  under_replicated: boolean
  no_leader: boolean
}

export interface KafkaTopic {
  name: string
  internal: boolean
  partition_count: number
  replication_factor: number
  under_replicated_partitions: number
  partitions_without_leader: number
  partitions: KafkaPartition[]
}

export interface KafkaGroup {
  name: string
  members: number
  total_lag: number
  lag_unknown: boolean
  topics: string[] | null
}

export interface KafkaView {
  broker: string
  topics: KafkaTopic[]
  groups: KafkaGroup[]
  topics_error?: string
  groups_error?: string
  truncated?: boolean
}
