package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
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
	defaultKafkaViewTimeout    = 20 * time.Second
	defaultKafkaViewMaxOutput  = 1 << 20
)

// kafkaBrokers are the template's broker service keys, tried in order.
var kafkaBrokers = []string{"kafka-1", "kafka-2", "kafka-3"}

type kafkaViewResponse struct {
	Broker      string            `json:"broker"`
	Topics      []kafkaview.Topic `json:"topics"`
	Groups      []kafkaview.Group `json:"groups"`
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

	timeout := rt.tunableDuration(r.Context(), runtimesettings.KeyKafkaViewTimeout, envKafkaViewTimeout, defaultKafkaViewTimeout)
	limit := rt.tunableInt(r.Context(), runtimesettings.KeyKafkaViewMaxOutputBytes, envKafkaViewMaxOutputBytes, defaultKafkaViewMaxOutput)
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	bootstrap := broker + ":9092"
	topicsOut, topicsTrunc, err := runKafkaTool(ctx, nodeRuntime, containerID, limit, "kafka-topics.sh", bootstrap, "--describe")
	if err != nil {
		rt.logger.Warn("api: kafka view: topics command failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not read topics from the cluster, check the brokers are healthy")
		return
	}
	resp := kafkaViewResponse{Broker: broker, Topics: kafkaview.ParseTopics(topicsOut), Truncated: topicsTrunc}
	groupsOut, groupsTrunc, err := runKafkaTool(ctx, nodeRuntime, containerID, limit, "kafka-consumer-groups.sh", bootstrap, "--describe", "--all-groups")
	if err != nil {
		rt.logger.Warn("api: kafka view: groups command failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		resp.GroupsError = "could not read consumer groups"
	}
	resp.Groups = kafkaview.ParseGroups(groupsOut)
	resp.Truncated = resp.Truncated || groupsTrunc
	if resp.Topics == nil {
		resp.Topics = []kafkaview.Topic{}
	}
	if resp.Groups == nil {
		resp.Groups = []kafkaview.Group{}
	}
	writeJSON(w, http.StatusOK, resp)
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
