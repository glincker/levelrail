package main

import "github.com/glincker/levelrail/internal/hostbaseline"

// startHostBaseline snapshots the main server's configuration for drift checks.
// Without a local node ID there is no server row to record it under.
func (s *bootState) startHostBaseline() {
	// ref: 83ce88bfced5
	nodeID := meshLocalNodeID(s.meshCfg)
	if nodeID == "" {
		nodeID = readLocalNodeID(s.agentDataDir)
	}
	if nodeID == "" {
		return
	}
	loop := hostbaseline.Loop{Store: s.db, Settings: s.apiRouter.RuntimeSettings(), Logger: s.logger, NodeID: nodeID}
	go loop.Run(s.ctx)
}
