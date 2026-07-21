package idgen

import (
	"fmt"

	"github.com/bwmarrin/snowflake"
)

const (
	MinWorkerID          int64 = 0
	MaxWorkerID          int64 = 31
	MinDataCenterID      int64 = 0
	MaxDataCenterID      int64 = 31
	workersPerDataCenter       = MaxWorkerID + 1
)

type Config struct {
	WorkerID     int64
	DataCenterID int64
}

func (c Config) Validate() error {
	if c.WorkerID < MinWorkerID || c.WorkerID > MaxWorkerID {
		return fmt.Errorf("snowflake worker id %d is outside [%d,%d]", c.WorkerID, MinWorkerID, MaxWorkerID)
	}
	if c.DataCenterID < MinDataCenterID || c.DataCenterID > MaxDataCenterID {
		return fmt.Errorf("snowflake datacenter id %d is outside [%d,%d]", c.DataCenterID, MinDataCenterID, MaxDataCenterID)
	}
	return nil
}

func (c Config) NodeID() int64 {
	return c.DataCenterID*workersPerDataCenter + c.WorkerID
}

type Generator struct {
	config Config
	node   *snowflake.Node
}

func New(config Config) (*Generator, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	node, err := snowflake.NewNode(config.NodeID())
	if err != nil {
		return nil, fmt.Errorf("create snowflake node %d: %w", config.NodeID(), err)
	}
	return &Generator{config: config, node: node}, nil
}

func (g *Generator) NextID() int64 {
	return g.node.Generate().Int64()
}

func (g *Generator) Config() Config {
	return g.config
}
