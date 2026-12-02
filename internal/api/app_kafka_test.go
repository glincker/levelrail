package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// kafkaFakeRuntime answers each Kafka tool with canned sample output.
type kafkaFakeRuntime struct {
	fakeExecAppRuntime
	cmds [][]string
}

func (f *kafkaFakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.cmds = append(f.cmds, cmd)
	out := ""
	switch {
	case strings.HasSuffix(cmd[0], "kafka-topics.sh"):
		out = "Topic: orders\tTopicId: x\tPartitionCount: 1\tReplicationFactor: 3\tConfigs: \n\tTopic: orders\tPartition: 0\tLeader: 1\tReplicas: 1,2,3\tIsr: 1,2\n"
	case strings.HasSuffix(cmd[0], "kafka-consumer-groups.sh"):
		out = "GROUP TOPIC PARTITION CURRENT-OFFSET LOG-END-OFFSET LAG CONSUMER-ID HOST CLIENT-ID\nbilling orders 0 1 4 3 c-1 /10.0.0.1 c\n"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func seedKafkaApp(t *testing.T, db *store.DB, template string) {
	t.Helper()
	svc := store.DesiredService{Name: "kafka-kafka-1", Image: "apache/kafka:3.8.0", Port: 9092, TemplateID: template}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func kafkaRouter(t *testing.T, fake *kafkaFakeRuntime) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return fake, nil }
	return NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver)), db
}

func TestHandleGetKafkaView(t *testing.T) {
	fake := &kafkaFakeRuntime{}
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true}
	rt, db := kafkaRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedKafkaApp(t, db, kafkaTemplateID)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/kafka-kafka-1/kafka", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got kafkaViewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Topics) != 1 || got.Topics[0].UnderReplicatedPartitions != 1 {
		t.Errorf("topics = %+v", got.Topics)
	}
	if len(got.Groups) != 1 || got.Groups[0].TotalLag != 3 || got.Groups[0].Members != 1 {
		t.Errorf("groups = %+v", got.Groups)
	}
	for _, cmd := range fake.cmds {
		joined := strings.Join(cmd, " ")
		if !strings.Contains(joined, "--command-config "+kafkaClientConfig) || strings.Contains(joined, "password") {
			t.Errorf("unexpected command %q", joined)
		}
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Error("response must not carry credentials")
	}
}

func TestHandleGetKafkaView_OtherTemplateNotFound(t *testing.T) {
	fake := &kafkaFakeRuntime{}
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true}
	rt, db := kafkaRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedKafkaApp(t, db, "redis")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/kafka-kafka-1/kafka", ""))
	if rec.Code != http.StatusNotFound || len(fake.cmds) != 0 {
		t.Errorf("status = %d, cmds = %d", rec.Code, len(fake.cmds))
	}
}
