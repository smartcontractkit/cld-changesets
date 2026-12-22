package evmcanceloperation

import (
	"fmt"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldfchain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	cldfdatastore "github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmstypes "github.com/smartcontractkit/mcms/types"
	"github.com/stretchr/testify/require"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

func TestValidateEVMChains(t *testing.T) {
	t.Parallel()

	selector := chainselectors.TEST_90000001.Selector
	unknownSelector := chainselectors.TEST_90000002.Selector
	rt := newEVMRuntime(t, selector)
	defaultEnv := rt.Environment()
	ids := []canceloperation.OperationID{{0: 0x01}}
	validUntil := uint32(time.Now().Add(2 * time.Hour).UTC().Unix()) //nolint:gosec // test timestamp

	envWithoutDeployerKey := defaultEnv
	chainWithoutKey := defaultEnv.BlockChains.EVMChains()[selector]
	chainWithoutKey.DeployerKey = nil
	envWithoutDeployerKey.BlockChains = cldfchain.NewBlockChains(map[uint64]cldfchain.BlockChain{selector: chainWithoutKey})

	tests := []struct {
		name    string
		env     cldf.Environment
		input   []canceloperation.SeqInput
		wantErr string
	}{
		{
			name: "valid with MCMS",
			env:  defaultEnv,
			input: []canceloperation.SeqInput{{
				ChainSelector: selector,
				OperationIDs:  ids,
				MCMS: &cldf.MCMSTimelockProposalInput{
					TimelockAction: mcmstypes.TimelockActionBypass,
					ValidUntil:     validUntil,
				},
			}},
		},
		{
			name:  "valid without MCMS",
			env:   defaultEnv,
			input: []canceloperation.SeqInput{{ChainSelector: selector, OperationIDs: ids}},
		},
		{
			name:    "chain not in environment",
			env:     defaultEnv,
			input:   []canceloperation.SeqInput{{ChainSelector: unknownSelector, OperationIDs: ids}},
			wantErr: fmt.Sprintf("EVM chain %d not found in environment", unknownSelector),
		},
		{
			name:    "no deployer key and no MCMS",
			env:     envWithoutDeployerKey,
			input:   []canceloperation.SeqInput{{ChainSelector: selector, OperationIDs: ids}},
			wantErr: fmt.Sprintf("no deployer key configured for EVM chain %d, and no MCMS input provided", selector),
		},
		{
			name: "no deployer key is fine with MCMS",
			env:  envWithoutDeployerKey,
			input: []canceloperation.SeqInput{{
				ChainSelector: selector,
				OperationIDs:  ids,
				MCMS: &cldf.MCMSTimelockProposalInput{
					TimelockAction: mcmstypes.TimelockActionSchedule,
					ValidUntil:     validUntil,
				},
			}},
		},
		{
			name:    "target timelock qualifier not in datastore",
			env:     defaultEnv,
			input:   []canceloperation.SeqInput{{ChainSelector: selector, Qualifier: "unknown", OperationIDs: ids}},
			wantErr: fmt.Sprintf("timelock not present on chain %d", selector),
		},
		{
			// The target Timelock resolves (empty qualifier), but the executing MCMS does not.
			name: "MCMS mcm contract not in datastore",
			env:  defaultEnv,
			input: []canceloperation.SeqInput{{
				ChainSelector: selector,
				OperationIDs:  ids,
				MCMS: &cldf.MCMSTimelockProposalInput{
					TimelockAction: mcmstypes.TimelockActionBypass,
					ValidUntil:     validUntil,
					Qualifier:      "unknown",
				},
			}},
			wantErr: fmt.Sprintf("mcm not present on chain %d", selector),
		},
		{
			name: "MCMS timelock contract not in datastore",
			env: func() cldf.Environment {
				env := defaultEnv
				ds := cldfdatastore.NewMemoryDataStore()

				err := ds.Merge(defaultEnv.DataStore)
				require.NoError(t, err)

				err = ds.Addresses().Add(cldfdatastore.AddressRef{
					ChainSelector: selector,
					Type:          "ProposerManyChainMultiSig",
					Version:       semver.MustParse("1.0.0"),
					Qualifier:     "unknown",
					Address:       "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				})
				require.NoError(t, err)

				env.DataStore = ds.Seal()

				return env
			}(),
			input: []canceloperation.SeqInput{{
				ChainSelector: selector,
				OperationIDs:  ids,
				MCMS: &cldf.MCMSTimelockProposalInput{
					TimelockAction: mcmstypes.TimelockActionSchedule,
					ValidUntil:     validUntil,
					Qualifier:      "unknown",
				},
			}},
			wantErr: fmt.Sprintf("timelock not present on chain %d", selector),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateEVMChains(tt.env, tt.input)

			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestParseEVMAddress(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    common.Address
		wantErr string
	}{
		{
			name: "valid",
			raw:  "0x00000000000000000000000000000000000000aa",
			want: common.HexToAddress("0x00000000000000000000000000000000000000aa"),
		},
		{
			name:    "not an address",
			raw:     "not-an-address",
			wantErr: `address "not-an-address" is not a valid EVM address`,
		},
		{
			name:    "zero address",
			raw:     "0x0000000000000000000000000000000000000000",
			wantErr: "address must not be zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseEVMAddress(tt.raw)

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}
