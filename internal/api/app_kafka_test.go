package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// kafkaFakeRuntime answers each Kafka tool with canned sample output.
type kafkaFakeRuntime struct {
	fakeExecAppRuntime
	mu       sync.Mutex
	cmds     [][]string
	delay    time.Duration
	hangTool string
}

func (f *kafkaFakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.mu.Lock()
	f.cmds = append(f.cmds, cmd)
	f.mu.Unlock()
	if f.hangTool != "" && strings.HasSuffix(cmd[0], f.hangTool) {
		pr, _ := io.Pipe()
		return pr, nil
	}
	time.Sleep(f.delay)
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

func getKafkaView(t *testing.T, rt *Router, cookie *http.Cookie) (kafkaViewResponse, int) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/kafka-kafka-1/kafka", ""))
	var got kafkaViewResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	return got, rec.Code
}

func TestKafkaView_RunsToolsInParallel(t *testing.T) {
	t.Setenv(envKafkaViewCacheSeconds, "0")
	fake := &kafkaFakeRuntime{delay: 300 * time.Millisecond}
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true}
	rt, db := kafkaRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedKafkaApp(t, db, kafkaTemplateID)
	start := time.Now()
	got, code := getKafkaView(t, rt, cookie)
	if code != http.StatusOK || len(got.Topics) != 1 || len(got.Groups) != 1 {
		t.Fatalf("code = %d got = %+v", code, got)
	}
	if el := time.Since(start); el >= 550*time.Millisecond {
		t.Errorf("tools ran serially, took %s", el)
	}
}

func TestKafkaView_OneSectionTimesOut(t *testing.T) {
	t.Setenv(envKafkaViewCacheSeconds, "0")
	t.Setenv(envKafkaViewTimeout, "2s")
	fake := &kafkaFakeRuntime{hangTool: "kafka-consumer-groups.sh"}
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true}
	rt, db := kafkaRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedKafkaApp(t, db, kafkaTemplateID)
	got, code := getKafkaView(t, rt, cookie)
	if code != http.StatusOK || len(got.Topics) != 1 || got.GroupsError == "" || got.TopicsError != "" {
		t.Errorf("code = %d got = %+v", code, got)
	}
}

func TestKafkaView_CacheHit(t *testing.T) {
	t.Setenv(envKafkaViewCacheSeconds, "60")
	kafkaViewCache.Clear()
	fake := &kafkaFakeRuntime{}
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true}
	rt, db := kafkaRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedKafkaApp(t, db, kafkaTemplateID)
	getKafkaView(t, rt, cookie)
	n := len(fake.cmds)
	got, _ := getKafkaView(t, rt, cookie)
	if len(fake.cmds) != n || len(got.Topics) != 1 {
		t.Errorf("cache miss: cmds %d -> %d", n, len(fake.cmds))
	}
}
