package main

import (
	"github.com/glincker/levelrail/internal/hostbaseline"
	"github.com/glincker/levelrail/internal/store"
)

// startHostBaseline snapshots the main server's configuration for drift checks.
// Without a node ID it is kept under the id the API serves this server as.
func (s *bootState) startHostBaseline() {
	// ref: 83ce88bfced5
	nodeID := meshLocalNodeID(s.meshCfg)
	if nodeID == "" {
		nodeID = readLocalNodeID(s.agentDataDir)
	}
	if nodeID == "" {
		nodeID = store.LocalNodeBaselineID
	}
	loop := hostbaseline.Loop{Store: s.db, Settings: s.apiRouter.RuntimeSettings(), Logger: s.logger, NodeID: nodeID}
	go loop.Run(s.ctx)
}
