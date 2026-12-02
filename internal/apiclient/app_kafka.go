package apiclient

import "context"

// KafkaTopic is one topic row of the kafka view.
type KafkaTopic struct {
	Name                      string `json:"name"`
	Internal                  bool   `json:"internal"`
	PartitionCount            int    `json:"partition_count"`
	ReplicationFactor         int    `json:"replication_factor"`
	UnderReplicatedPartitions int    `json:"under_replicated_partitions"`
	PartitionsWithoutLeader   int    `json:"partitions_without_leader"`
}

// KafkaGroup is one consumer group row of the kafka view.
type KafkaGroup struct {
	Name       string `json:"name"`
	Members    int    `json:"members"`
	TotalLag   int64  `json:"total_lag"`
	LagUnknown bool   `json:"lag_unknown"`
}

// KafkaView is the body of GET /api/v1/apps/{name}/kafka.
type KafkaView struct {
	Broker      string       `json:"broker"`
	Topics      []KafkaTopic `json:"topics"`
	Groups      []KafkaGroup `json:"groups"`
	TopicsError string       `json:"topics_error,omitempty"`
	GroupsError string       `json:"groups_error,omitempty"`
	Truncated   bool         `json:"truncated,omitempty"`
}

// AppKafka calls GET /api/v1/apps/{name}/kafka.
func (c *Client) AppKafka(ctx context.Context, name string) (KafkaView, error) {
	return getJSON[KafkaView](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/kafka")
}
