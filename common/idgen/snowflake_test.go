package idgen_test

import (
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
)

func TestSnowflakeRejectsOutOfRangeConfiguration(t *testing.T) {
	tests := []idgen.Config{
		{WorkerID: -1, DataCenterID: 0},
		{WorkerID: 32, DataCenterID: 0},
		{WorkerID: 0, DataCenterID: -1},
		{WorkerID: 0, DataCenterID: 32},
	}
	for _, config := range tests {
		_, err := idgen.New(config)
		testutil.Error(t, err)
	}
}

func TestDifferentNodeConfigurationsDoNotCollide(t *testing.T) {
	first, err := idgen.New(idgen.Config{WorkerID: 1, DataCenterID: 2})
	testutil.NoError(t, err)
	second, err := idgen.New(idgen.Config{WorkerID: 2, DataCenterID: 2})
	testutil.NoError(t, err)

	const count = 10_000
	ids := make(map[int64]struct{}, count*2)
	for range count {
		ids[first.NextID()] = struct{}{}
		ids[second.NextID()] = struct{}{}
	}
	if len(ids) != count*2 {
		t.Fatalf("generated %d unique ids, want %d", len(ids), count*2)
	}
}
