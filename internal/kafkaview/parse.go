// Package kafkaview turns the text the Kafka command line tools print into
// plain structures. It was checked against captured sample output only, not
// against every Kafka release.
package kafkaview

import (
	"bufio"
	"sort"
	"strconv"
	"strings"
)

// Partition is one partition row of a topic description.
type Partition struct {
	ID              int   `json:"id"`
	Leader          int   `json:"leader"`
	Replicas        []int `json:"replicas"`
	InSyncReplicas  []int `json:"in_sync_replicas"`
	UnderReplicated bool  `json:"under_replicated"`
	NoLeader        bool  `json:"no_leader"`
}

// Topic is one described topic.
type Topic struct {
	Name                      string      `json:"name"`
	Internal                  bool        `json:"internal"`
	PartitionCount            int         `json:"partition_count"`
	ReplicationFactor         int         `json:"replication_factor"`
	UnderReplicatedPartitions int         `json:"under_replicated_partitions"`
	PartitionsWithoutLeader   int         `json:"partitions_without_leader"`
	Partitions                []Partition `json:"partitions"`
}

// Group is one consumer group with its summed lag.
type Group struct {
	Name       string   `json:"name"`
	Members    int      `json:"members"`
	TotalLag   int64    `json:"total_lag"`
	LagUnknown bool     `json:"lag_unknown"`
	Topics     []string `json:"topics"`
}

// fields splits a tab separated "Key: value" line into a map.
func fields(line string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(line, "\t") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

func intList(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// ParseTopics reads kafka-topics.sh --describe output.
func ParseTopics(out string) []Topic {
	var topics []Topic
	idx := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := fields(line)
		name := f["Topic"]
		if name == "" {
			continue
		}
		i, seen := idx[name]
		if !seen {
			topics = append(topics, Topic{Name: name, Internal: strings.HasPrefix(name, "__")})
			i = len(topics) - 1
			idx[name] = i
		}
		t := &topics[i]
		if pc, ok := f["PartitionCount"]; ok {
			t.PartitionCount, _ = strconv.Atoi(pc)
			t.ReplicationFactor, _ = strconv.Atoi(f["ReplicationFactor"])
			continue
		}
		pid, err := strconv.Atoi(f["Partition"])
		if err != nil {
			continue
		}
		p := Partition{ID: pid, Leader: -1, Replicas: intList(f["Replicas"]), InSyncReplicas: intList(f["Isr"])}
		if l, err := strconv.Atoi(f["Leader"]); err == nil {
			p.Leader = l
		}
		p.NoLeader = p.Leader < 0
		p.UnderReplicated = len(p.InSyncReplicas) < len(p.Replicas)
		if p.UnderReplicated {
			t.UnderReplicatedPartitions++
		}
		if p.NoLeader {
			t.PartitionsWithoutLeader++
		}
		t.Partitions = append(t.Partitions, p)
	}
	for i := range topics {
		t := &topics[i]
		if t.PartitionCount == 0 {
			t.PartitionCount = len(t.Partitions)
		}
		if t.ReplicationFactor == 0 && len(t.Partitions) > 0 {
			t.ReplicationFactor = len(t.Partitions[0].Replicas)
		}
	}
	sort.SliceStable(topics, func(a, b int) bool {
		if topics[a].Internal != topics[b].Internal {
			return !topics[a].Internal
		}
		return topics[a].Name < topics[b].Name
	})
	return topics
}

// ParseGroups reads kafka-consumer-groups.sh --describe --all-groups output.
// Columns are located by header name, so extra columns in other releases do
// not shift the values.
func ParseGroups(out string) []Group {
	var groups []Group
	idx := map[string]int{}
	members := map[string]map[string]bool{}
	topicSet := map[string]map[string]bool{}
	col := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		parts := strings.Fields(sc.Text())
		if len(parts) == 0 {
			continue
		}
		if parts[0] == "GROUP" {
			col = map[string]int{}
			for i, h := range parts {
				col[h] = i
			}
			continue
		}
		gi, ti, li := col["GROUP"], col["TOPIC"], col["LAG"]
		if _, ok := col["LAG"]; !ok || len(parts) <= max(gi, ti, li) {
			continue
		}
		if pi, ok := col["PARTITION"]; ok && pi < len(parts) {
			if _, err := strconv.Atoi(parts[pi]); err != nil {
				continue
			}
		}
		name := parts[gi]
		i, seen := idx[name]
		if !seen {
			groups = append(groups, Group{Name: name})
			i = len(groups) - 1
			idx[name] = i
			members[name] = map[string]bool{}
			topicSet[name] = map[string]bool{}
		}
		g := &groups[i]
		if parts[ti] != "-" {
			topicSet[name][parts[ti]] = true
		}
		if ci, ok := col["CONSUMER-ID"]; ok && ci < len(parts) && parts[ci] != "-" {
			members[name][parts[ci]] = true
		}
		if n, err := strconv.ParseInt(parts[li], 10, 64); err == nil {
			g.TotalLag += n
		} else {
			g.LagUnknown = true
		}
	}
	for i := range groups {
		g := &groups[i]
		g.Members = len(members[g.Name])
		for t := range topicSet[g.Name] {
			g.Topics = append(g.Topics, t)
		}
		sort.Strings(g.Topics)
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Name < groups[b].Name })
	return groups
}
