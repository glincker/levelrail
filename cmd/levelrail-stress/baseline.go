package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// DBQueue is the time spent waiting for a database connection during the
// phases. The writer pool holds one connection, so its wait is the write queue.
type DBQueue struct {
	WriteWaits      int64   `json:"write_waits"`
	WriteWaitMs     float64 `json:"write_wait_ms"`
	ReadPoolEnabled bool    `json:"read_pool_enabled"`
	ReadWaits       int64   `json:"read_waits"`
	ReadWaitMs      float64 `json:"read_wait_ms"`
}

// dbCounters are the control plane's cumulative pool wait readings.
type dbCounters struct {
	WaitCount       int64   `json:"wait_count"`
	WaitMS          float64 `json:"wait_ms"`
	ReadPoolEnabled bool    `json:"read_pool_enabled"`
	ReadWaitCount   int64   `json:"read_wait_count"`
	ReadWaitMS      float64 `json:"read_wait_ms"`
}

func readDBCounters(ctx context.Context, c *http.Client, api string) (dbCounters, error) {
	// ref: d6c16b06f01c
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/api/v1/system/control-plane-health", nil)
	if err != nil {
		return dbCounters{}, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return dbCounters{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return dbCounters{}, fmt.Errorf("control plane health: status %d", resp.StatusCode)
	}
	var body struct {
		DB *dbCounters `json:"db"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return dbCounters{}, fmt.Errorf("control plane health: %w", err)
	}
	if body.DB == nil {
		return dbCounters{}, fmt.Errorf("control plane health: no db metrics")
	}
	return *body.DB, nil
}

func queueDelta(before, after dbCounters) *DBQueue {
	return &DBQueue{
		WriteWaits: after.WaitCount - before.WaitCount, WriteWaitMs: after.WaitMS - before.WaitMS,
		ReadPoolEnabled: after.ReadPoolEnabled,
		ReadWaits:       after.ReadWaitCount - before.ReadWaitCount, ReadWaitMs: after.ReadWaitMS - before.ReadWaitMS,
	}
}

// cpuProfileSeconds keeps the capture inside the load window.
func cpuProfileSeconds(load time.Duration) int {
	return max(1, int(load/time.Second)-2)
}

// captureCPUProfile saves a control plane CPU profile, the input for default.pgo.
func captureCPUProfile(ctx context.Context, pprofURL, path string, seconds int) error {
	url := fmt.Sprintf("%s/debug/pprof/profile?seconds=%d", pprofURL, seconds)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// No client timeout: the response only starts after the capture window.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
