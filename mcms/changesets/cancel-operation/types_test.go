package canceloperation

import (
	"testing"

	cldfchain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/stretchr/testify/require"
)

func TestParseOperationID(t *testing.T) {
	t.Parallel()

	upper := testOpID2
	upper[0] = 0xab

	tests := []struct {
		name    string
		raw     string
		want    OperationID
		wantErr string
	}{
		{
			name: "0x prefix",
			raw:  testID1,
			want: testOpID1,
		},
		{
			name: "no prefix",
			raw:  testID2,
			want: testOpID2,
		},
		{
			name: "uppercase prefix and digits",
			raw:  "0XAB" + testID2[2:],
			want: upper,
		},
		{
			name:    "empty",
			raw:     "",
			wantErr: "operation id must not be empty",
		},
		{
			name:    "only prefix",
			raw:     "0x",
			wantErr: "operation id must not be empty",
		},
		{
			name:    "not hex",
			raw:     "0xzz",
			wantErr: `operation id "0xzz" is not valid hex`,
		},
		{
			name:    "too short",
			raw:     "0x1234",
			wantErr: `operation id "0x1234" must be 32 bytes, got 2`,
		},
		{
			name:    "too long",
			raw:     testID1 + "11",
			wantErr: "must be 32 bytes, got 33",
		},
		{
			name:    "zero",
			raw:     "0x0000000000000000000000000000000000000000000000000000000000000000",
			wantErr: "operation id must not be zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseOperationID(tt.raw)

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestOperationID_Hex(t *testing.T) {
	t.Parallel()

	operationID, err := ParseOperationID(testID1)
	require.NoError(t, err)

	got := operationID.Hex()

	require.Equal(t, testID1, got)
}

func TestEnvFromDeps(t *testing.T) {
	t.Parallel()

	blockChains := cldfchain.NewBlockChains(nil)
	ds := datastore.NewMemoryDataStore().Seal()

	env := EnvFromDeps(Deps{BlockChains: blockChains, DataStore: ds})

	require.Equal(t, blockChains, env.BlockChains)
	require.Equal(t, ds, env.DataStore)
}
