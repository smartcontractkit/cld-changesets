package stellardeploy

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stretchr/testify/require"

	"github.com/ethereum/go-ethereum/common"
	chainselectors "github.com/smartcontractkit/chain-selectors"
	mcmstypes "github.com/smartcontractkit/mcms/types"
)

func testInitContractID(t *testing.T, seed byte) string {
	t.Helper()

	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = seed + byte(i)
	}

	id, err := strkey.Encode(strkey.VersionByteContract, raw)
	require.NoError(t, err)

	return id
}

func testInitMCMSConfig(t *testing.T) mcmstypes.Config {
	t.Helper()

	cfg, err := mcmstypes.NewConfig(
		1,
		[]common.Address{
			common.HexToAddress("0x1111111111111111111111111111111111111111"),
		},
		nil,
	)
	require.NoError(t, err)

	return cfg
}

func TestMCMSConstructorArgs_Valid(t *testing.T) {
	t.Parallel()

	cfg := testInitMCMSConfig(t)

	args, err := mcmsConstructorArgs(mcmsConstructorInput{
		Owner:         testStellarAccountAddress(t),
		ChainID:       chainselectors.STELLAR_LOCALNET.ChainID,
		Config:        &cfg,
		InstanceLabel: "proposer",
	})

	require.NoError(t, err)
	require.Len(t, args, 7)
}

func TestMCMSConstructorArgs_InvalidInput(t *testing.T) {
	t.Parallel()

	cfg := testInitMCMSConfig(t)

	valid := mcmsConstructorInput{
		Owner:         testStellarAccountAddress(t),
		ChainID:       chainselectors.STELLAR_LOCALNET.ChainID,
		Config:        &cfg,
		InstanceLabel: "PROPOSER",
	}

	tests := []struct {
		name    string
		mutate  func(*mcmsConstructorInput)
		wantErr string
	}{
		{
			name: "empty owner",
			mutate: func(in *mcmsConstructorInput) {
				in.Owner = ""
			},
			wantErr: "owner is empty",
		},
		{
			name: "empty chain ID",
			mutate: func(in *mcmsConstructorInput) {
				in.ChainID = ""
			},
			wantErr: "chain ID is empty",
		},
		{
			name: "nil config",
			mutate: func(in *mcmsConstructorInput) {
				in.Config = nil
			},
			wantErr: "config is nil",
		},
		{
			name: "empty instance label",
			mutate: func(in *mcmsConstructorInput) {
				in.InstanceLabel = ""
			},
			wantErr: "instance label is empty",
		},
		{
			name: "instance label too long",
			mutate: func(in *mcmsConstructorInput) {
				in.InstanceLabel = strings.Repeat("a", 33)
			},
			wantErr: "exceeds 32 bytes",
		},
		{
			name: "invalid config",
			mutate: func(in *mcmsConstructorInput) {
				invalidConfig := mcmstypes.Config{}
				in.Config = &invalidConfig
			},
			wantErr: "validate stellar MCMS config",
		},
		{
			name: "unknown chain ID",
			mutate: func(in *mcmsConstructorInput) {
				in.ChainID = "unknown-chain-id"
			},
			wantErr: "get stellar network passphrase from chain ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			input := valid
			tt.mutate(&input)

			_, err := mcmsConstructorArgs(input)

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestTimelockConstructorArgs_InvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*testing.T, *timelockConstructorInput)
		wantErr string
	}{
		{
			name: "empty proposers",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Proposers = nil
			},
			wantErr: "proposers are empty",
		},
		{
			name: "empty cancellers",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Cancellers = nil
			},
			wantErr: "cancellers are empty",
		},
		{
			name: "empty bypassers",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Bypassers = nil
			},
			wantErr: "bypassers are empty",
		},
		{
			name: "empty proposer address",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Proposers = []string{""}
			},
			wantErr: "proposers[0] is empty",
		},
		{
			name: "empty canceller address",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Cancellers = []string{""}
			},
			wantErr: "cancellers[0] is empty",
		},
		{
			name: "empty bypasser address",
			mutate: func(_ *testing.T, in *timelockConstructorInput) {
				in.Bypassers = []string{""}
			},
			wantErr: "bypassers[0] is empty",
		},
		{
			name: "duplicate proposer",
			mutate: func(t *testing.T, in *timelockConstructorInput) {
				t.Helper()
				address := testInitContractID(t, 90)
				in.Proposers = []string{address, address}
			},
			wantErr: "proposers contains duplicate address",
		},
		{
			name: "duplicate canceller",
			mutate: func(t *testing.T, in *timelockConstructorInput) {
				t.Helper()
				address := testInitContractID(t, 91)
				in.Cancellers = []string{address, address}
			},
			wantErr: "cancellers contains duplicate address",
		},
		{
			name: "duplicate bypasser",
			mutate: func(t *testing.T, in *timelockConstructorInput) {
				t.Helper()
				address := testInitContractID(t, 92)
				in.Bypassers = []string{address, address}
			},
			wantErr: "bypassers contains duplicate address",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			input := timelockConstructorInput{
				MinDelay:   123,
				Proposers:  []string{testInitContractID(t, 20)},
				Cancellers: []string{testInitContractID(t, 30)},
				Bypassers:  []string{testInitContractID(t, 40)},
			}
			tt.mutate(t, &input)

			_, err := timelockConstructorArgs(input)

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}
