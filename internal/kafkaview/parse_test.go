package kafkaview

import "testing"

const topicsSample = "Topic: orders\tTopicId: AbCdEf\tPartitionCount: 3\tReplicationFactor: 3\tConfigs: min.insync.replicas=2\n" +
	"\tTopic: orders\tPartition: 0\tLeader: 1\tReplicas: 1,2,3\tIsr: 1,2,3\n" +
	"\tTopic: orders\tPartition: 1\tLeader: 2\tReplicas: 2,3,1\tIsr: 2,3\n" +
	"\tTopic: orders\tPartition: 2\tLeader: none\tReplicas: 3,1,2\tIsr: \n" +
	"Topic: __consumer_offsets\tTopicId: Zz\tPartitionCount: 1\tReplicationFactor: 3\tConfigs: \n" +
	"\tTopic: __consumer_offsets\tPartition: 0\tLeader: 3\tReplicas: 3,1,2\tIsr: 3,1,2\n"

func TestParseTopics(t *testing.T) {
	topics := ParseTopics(topicsSample)
	if len(topics) != 2 || topics[0].Name != "orders" || !topics[1].Internal {
		t.Fatalf("topics = %+v", topics)
	}
	o := topics[0]
	if o.PartitionCount != 3 || o.ReplicationFactor != 3 {
		t.Errorf("counts = %d/%d", o.PartitionCount, o.ReplicationFactor)
	}
	if o.UnderReplicatedPartitions != 2 || o.PartitionsWithoutLeader != 1 {
		t.Errorf("under = %d, noleader = %d", o.UnderReplicatedPartitions, o.PartitionsWithoutLeader)
	}
	if o.Partitions[0].UnderReplicated || !o.Partitions[1].UnderReplicated {
		t.Errorf("partition flags wrong: %+v", o.Partitions)
	}
}

const groupsSample = "\nGROUP  TOPIC  PARTITION  CURRENT-OFFSET  LOG-END-OFFSET  LAG  CONSUMER-ID  HOST  CLIENT-ID\n" +
	"billing orders 0 10 12 2 consumer-billing-1-aaa /172.18.0.5 consumer-billing-1\n" +
	"billing orders 1 7 7 0 consumer-billing-1-aaa /172.18.0.5 consumer-billing-1\n" +
	"billing orders 2 3 9 6 consumer-billing-2-bbb /172.18.0.6 consumer-billing-2\n" +
	"\nConsumer group 'idle' has no active members.\n\n" +
	"GROUP  TOPIC  PARTITION  CURRENT-OFFSET  LOG-END-OFFSET  LAG  CONSUMER-ID  HOST  CLIENT-ID\n" +
	"idle orders 0 4 9 5 - - -\n" +
	"idle orders 1 - 3 - - - -\n"

func TestParseGroups(t *testing.T) {
	groups := ParseGroups(groupsSample)
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	b, i := groups[0], groups[1]
	if b.Name != "billing" || b.Members != 2 || b.TotalLag != 8 || b.LagUnknown {
		t.Errorf("billing = %+v", b)
	}
	if i.Name != "idle" || i.Members != 0 || i.TotalLag != 5 || !i.LagUnknown {
		t.Errorf("idle = %+v", i)
	}
}

func TestParseEmpty(t *testing.T) {
	if len(ParseTopics("")) != 0 || len(ParseGroups("")) != 0 {
		t.Error("empty input must give no rows")
	}
}
