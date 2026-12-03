package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintKafkaView(t *testing.T) {
	var buf bytes.Buffer
	printKafkaView(&buf, apiclient.KafkaView{
		Topics: []apiclient.KafkaTopic{{Name: "orders", PartitionCount: 3, ReplicationFactor: 2, UnderReplicatedPartitions: 1}},
		Groups: []apiclient.KafkaGroup{{Name: "billing", Members: 2, TotalLag: 40}, {Name: "x", LagUnknown: true}},
	})
	out := buf.String()
	for _, want := range []string{"orders", "REPLICATION", "true", "billing", "40", "unknown"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %q", want, out)
		}
	}
}

func TestPrintKafkaViewSectionErrors(t *testing.T) {
	var buf bytes.Buffer
	printKafkaView(&buf, apiclient.KafkaView{TopicsError: "timed out", GroupsError: "denied"})
	out := buf.String()
	if !strings.Contains(out, "topics unavailable: timed out") || !strings.Contains(out, "consumer groups unavailable: denied") {
		t.Errorf("output = %q, want both section errors", out)
	}
}

func TestRun_AppsKafka(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"broker":"b","topics":[{"name":"orders","partition_count":3,"replication_factor":1}],"groups":[{"name":"billing","members":1,"total_lag":5}]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "kafka", "bus", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/bus/kafka" {
		t.Errorf("path = %q", gotPath)
	}
	if !strings.Contains(stdout, "orders") || !strings.Contains(stdout, "billing") {
		t.Errorf("stdout = %q, want topic and group", stdout)
	}
}
