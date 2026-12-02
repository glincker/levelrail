package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/kafkaview"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kafkaTemplateID            = "kafka-cluster"
	kafkaBinDir                = "/opt/kafka/bin/"
	kafkaClientConfig          = "/tmp/client.properties"
	envKafkaViewTimeout        = "APP_KAFKA_VIEW_TIMEOUT"
	envKafkaViewMaxOutputBytes = "APP_KAFKA_VIEW_MAX_OUTPUT_BYTES"
	envKafkaViewCacheSeconds   = "APP_KAFKA_VIEW_CACHE_SECONDS"
	defaultKafkaViewTimeout    = 30 * time.Second
	defaultKafkaViewMaxOutput  = 1 << 20
	defaultKafkaViewCacheSecs  = 15
)

type kafkaCacheEntry struct {
	resp kafkaViewResponse
	at   time.Time
}

// kafkaViewCache holds the last good view per app. The view is app-level data
// behind the same read ability and per-app check on every call, never shaped by
// the caller, so one entry can serve any caller that passed those checks.
var kafkaViewCache sync.Map

// kafkaBrokers are the template's broker service keys, tried in order.
var kafkaBrokers = []string{"kafka-1", "kafka-2", "kafka-3"}

type kafkaViewResponse struct {
	Broker      string            `json:"broker"`
	Topics      []kafkaview.Topic `json:"topics"`
	Groups      []kafkaview.Group `json:"groups"`
	TopicsError string            `json:"topics_error,omitempty"`
	GroupsError string            `json:"groups_error,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
}

// handleGetKafkaView handles GET /api/v1/apps/{name}/kafka: a read-only view of
// topics and consumer group lag for an app deployed from the kafka-cluster
// template. It runs the Kafka tools inside a broker container with the client
// settings file the broker wrote at start, so no credential is read or returned.
func (rt *Router) handleGetKafkaView(w http.ResponseWriter, r *http.Request) {
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	if svc.TemplateID != kafkaTemplateID {
		writeError(w, http.StatusNotFound, "this app was not deployed from the kafka-cluster template")
		return
	}
	members, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: kafka view: list apps failed", err, slog.String("name", svc.Name))
		return
	}
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "app's node is not currently reachable")
		return
	}
	broker, containerID, ok := rt.findKafkaBroker(r.Context(), nodeRuntime, svc, members)
	if !ok {
		writeError(w, http.StatusConflict, "no running Kafka broker found yet, retry shortly")
		return
	}

	cacheTTL := rt.kafkaViewCacheTTL(r.Context())
	if v, ok := kafkaViewCache.Load(svc.AppID); ok && cacheTTL > 0 {
		if e := v.(kafkaCacheEntry); time.Since(e.at) < cacheTTL {
			writeJSON(w, http.StatusOK, e.resp)
			return
		}
	}

	timeout := rt.tunableDuration(r.Context(), runtimesettings.KeyKafkaViewTimeout, envKafkaViewTimeout, defaultKafkaViewTimeout)
	limit := rt.tunableInt(r.Context(), runtimesettings.KeyKafkaViewMaxOutputBytes, envKafkaViewMaxOutputBytes, defaultKafkaViewMaxOutput)
	bootstrap := broker + ":9092"

	// Each JVM call gets its own timeout and they run side by side, so one slow
	// section cannot starve the other on a single core host.
	var topicsOut, groupsOut string
	var topicsTrunc, groupsTrunc bool
	var topicsErr, groupsErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		topicsOut, topicsTrunc, topicsErr = runKafkaTool(ctx, nodeRuntime, containerID, limit, "kafka-topics.sh", bootstrap, "--describe")
	}()
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		groupsOut, groupsTrunc, groupsErr = runKafkaTool(ctx, nodeRuntime, containerID, limit, "kafka-consumer-groups.sh", bootstrap, "--describe", "--all-groups")
	}()
	wg.Wait()

	resp := kafkaViewResponse{Broker: broker, Truncated: topicsTrunc || groupsTrunc}
	if topicsErr != nil {
		rt.logger.Warn("api: kafka view: topics command failed", slog.String("name", svc.Name), slog.String("error", topicsErr.Error()))
		resp.TopicsError = "could not read topics"
	} else {
		resp.Topics = kafkaview.ParseTopics(topicsOut)
	}
	if groupsErr != nil {
		rt.logger.Warn("api: kafka view: groups command failed", slog.String("name", svc.Name), slog.String("error", groupsErr.Error()))
		resp.GroupsError = "could not read consumer groups"
	} else {
		resp.Groups = kafkaview.ParseGroups(groupsOut)
	}
	if resp.Topics == nil {
		resp.Topics = []kafkaview.Topic{}
	}
	if resp.Groups == nil {
		resp.Groups = []kafkaview.Group{}
	}
	if topicsErr != nil && groupsErr != nil {
		writeError(w, http.StatusBadGateway, "could not read topics from the cluster, check the brokers are healthy")
		return
	}
	if topicsErr == nil && groupsErr == nil && cacheTTL > 0 {
		kafkaViewCache.Store(svc.AppID, kafkaCacheEntry{resp: resp, at: time.Now()})
	}
	writeJSON(w, http.StatusOK, resp)
}

// kafkaViewCacheTTL reads kafka.view_cache_seconds; 0 turns the cache off.
func (rt *Router) kafkaViewCacheTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings != nil {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyKafkaViewCacheSeconds)) * time.Second
	}
	return time.Duration(envIntDefault(envKafkaViewCacheSeconds, defaultKafkaViewCacheSecs)) * time.Second
}

// findKafkaBroker returns the short name and container ID of the first running
// broker of svc's app.
func (rt *Router) findKafkaBroker(ctx context.Context, node docker.Runtime, svc *store.DesiredService, members []store.DesiredService) (string, string, bool) {
	for _, key := range kafkaBrokers {
		for i := range members {
			m := members[i]
			if m.AppID != svc.AppID || m.TemplateID != kafkaTemplateID || !strings.HasSuffix(m.Name, "-"+key) && m.Name != key {
				continue
			}
			inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
			state, err := node.InspectByName(inspectCtx, application.ContainerName(m.Name, application.NameImage(m), m.RestartNonce))
			cancel()
			if err == nil && state != nil && state.Running {
				return key, state.ID, true
			}
		}
	}
	return "", "", false
}

// runKafkaTool runs one Kafka CLI tool with the broker's own client settings
// and returns its output capped at limit bytes.
func runKafkaTool(ctx context.Context, node docker.Runtime, containerID string, limit int, tool, bootstrap string, args ...string) (string, bool, error) {
	cmd := append([]string{kafkaBinDir + tool, "--bootstrap-server", bootstrap, "--command-config", kafkaClientConfig}, args...)
	rc, err := node.Exec(ctx, containerID, cmd)
	if err != nil {
		return "", false, err
	}
	type result struct {
		out *cappedWriter
		err error
	}
	done := make(chan result, 1)
	go func() {
		capped := &cappedWriter{limit: limit}
		_, readErr := io.Copy(capped, rc)
		done <- result{capped, readErr}
	}()
	select {
	case res := <-done:
		_ = rc.Close()
		var exitErr *docker.ExecExitError
		if res.err != nil && errors.As(res.err, &exitErr) {
			return "", false, fmt.Errorf("%s exited with code %d", tool, exitErr.ExitCode)
		}
		if res.err != nil {
			return "", false, res.err
		}
		return res.out.buf.String(), res.out.truncated(), nil
	case <-ctx.Done():
		_ = rc.Close()
		return "", false, fmt.Errorf("%s timed out", tool)
	}
}
