package evmcanceloperation

import (
	"fmt"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/changeset/sequenceutils"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmsbindings "github.com/smartcontractkit/mcms/sdk/evm/bindings"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

func TestRunEVMCancelOperation(t *testing.T) {
	t.Parallel()

	selector := chainselectors.TEST_90000001.Selector
	validUntil := uint32(time.Now().Add(2 * time.Hour).UTC().Unix()) //nolint:gosec // test timestamp
	unscheduledID := canceloperation.OperationID{0: 0x01}
	abi, err := mcmsbindings.RBACTimelockMetaData.GetAbi()
	require.NoError(t, err)

	cancelBatchOp := func(timelock common.Address, id canceloperation.OperationID) mcmstypes.BatchOperation {
		payload, err := abi.Pack("cancel", id)
		require.NoError(t, err)

		return mcmstypes.BatchOperation{
			ChainSelector: mcmstypes.ChainSelector(selector),
			Transactions: []mcmstypes.Transaction{{
				ContractType:     "RBACTimelock",
				Tags:             []string{},
				To:               timelock.Hex(),
				Data:             payload,
				AdditionalFields: []byte(`{"value":0}`),
			}},
		}
	}

	defaultSetup := func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, []canceloperation.OperationID) {
		t.Helper()
		rt := newEVMRuntime(t, selector)
		env := rt.Environment()
		chain := env.BlockChains.EVMChains()[selector]
		timelock := timelockFromEnv(t, env, selector)
		scheduled := []canceloperation.OperationID{
			scheduleOperation(t, chain, timelock, 1),
			scheduleOperation(t, chain, timelock, 2),
			scheduleOperation(t, chain, timelock, 3),
		}
		return env, chain, timelock, scheduled //nolint:nlreturn
	}

	tests := []struct {
		name    string
		input   func(common.Address, []canceloperation.OperationID) canceloperation.SeqInput
		setup   func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, []canceloperation.OperationID)
		want    func(common.Address, []canceloperation.OperationID) sequenceutils.OnChainOutput
		wantErr string
	}{
		{
			name: "MCMS schedule",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{
					ChainSelector: selector,
					OperationIDs:  scheduled,
					MCMS:          &cldf.MCMSTimelockProposalInput{TimelockAction: mcmstypes.TimelockActionSchedule, ValidUntil: validUntil},
				}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, scheduled []canceloperation.OperationID) sequenceutils.OnChainOutput {
				return sequenceutils.OnChainOutput{BatchOps: []mcmstypes.BatchOperation{
					cancelBatchOp(timelock, scheduled[0]),
					cancelBatchOp(timelock, scheduled[1]),
					cancelBatchOp(timelock, scheduled[2]),
				}}
			},
		},
		{
			name: "MCMS bypass",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{
					ChainSelector: selector,
					OperationIDs:  scheduled,
					MCMS:          &cldf.MCMSTimelockProposalInput{TimelockAction: mcmstypes.TimelockActionBypass, ValidUntil: validUntil},
				}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, scheduled []canceloperation.OperationID) sequenceutils.OnChainOutput {
				return sequenceutils.OnChainOutput{BatchOps: []mcmstypes.BatchOperation{
					cancelBatchOp(timelock, scheduled[0]),
					cancelBatchOp(timelock, scheduled[1]),
					cancelBatchOp(timelock, scheduled[2]),
				}}
			},
		},
		{
			// The MCMS qualifier selects the executing Timelock/MCMS only; the sequence must still
			// target the Timelock selected by the input qualifier.
			name: "MCMS qualifier is independent of the target timelock qualifier",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{
					ChainSelector: selector,
					OperationIDs:  scheduled,
					MCMS: &cldf.MCMSTimelockProposalInput{
						TimelockAction: mcmstypes.TimelockActionBypass,
						ValidUntil:     validUntil,
						Qualifier:      "another-timelock",
					},
				}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, scheduled []canceloperation.OperationID) sequenceutils.OnChainOutput {
				return sequenceutils.OnChainOutput{BatchOps: []mcmstypes.BatchOperation{
					cancelBatchOp(timelock, scheduled[0]),
					cancelBatchOp(timelock, scheduled[1]),
					cancelBatchOp(timelock, scheduled[2]),
				}}
			},
		},
		{
			name: "without MCMS cancels the operations on-chain",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{ChainSelector: selector, OperationIDs: scheduled}
			},
			setup: defaultSetup,
			want: func(common.Address, []canceloperation.OperationID) sequenceutils.OnChainOutput {
				return sequenceutils.OnChainOutput{}
			},
		},
		{
			// A second run would revert on-chain (the operations are no longer pending). The operations
			// framework returns the previous successful reports instead of re-sending, so a re-run resumes
			// where it stopped.
			name: "without MCMS, re-run reuses the previous reports",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{ChainSelector: selector, OperationIDs: scheduled}
			},
			setup: func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, []canceloperation.OperationID) {
				t.Helper()
				env, chain, timelock, scheduled := defaultSetup(t)
				_, err := runEVMCancelOperation(
					env.OperationsBundle,
					canceloperation.Deps{BlockChains: env.BlockChains, DataStore: env.DataStore},
					canceloperation.SeqInput{ChainSelector: selector, OperationIDs: scheduled},
				)
				require.NoError(t, err)
				return env, chain, timelock, scheduled //nolint:nlreturn
			},
			want: func(common.Address, []canceloperation.OperationID) sequenceutils.OnChainOutput {
				return sequenceutils.OnChainOutput{}
			},
		},
		{
			name: "chain not in environment",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{
					ChainSelector: chainselectors.TEST_90000002.Selector,
					OperationIDs:  scheduled,
				}
			},
			setup:   defaultSetup,
			wantErr: "not found in environment",
		},
		{
			name: "timelock qualifier not in datastore",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{ChainSelector: selector, Qualifier: "unknown-qualifier", OperationIDs: scheduled}
			},
			setup:   defaultSetup,
			wantErr: "timelock not present on chain",
		},
		{
			name: "on-chain failure is reported with chain and operation id",
			input: func(common.Address, []canceloperation.OperationID) canceloperation.SeqInput {
				return canceloperation.SeqInput{ChainSelector: selector, OperationIDs: []canceloperation.OperationID{unscheduledID}}
			},
			setup:   defaultSetup,
			wantErr: fmt.Sprintf("chain %d operation %s", selector, unscheduledID.Hex()),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env, chain, timelock, scheduled := tt.setup(t)
			input := tt.input(timelock, scheduled)
			deps := canceloperation.Deps{BlockChains: env.BlockChains, DataStore: env.DataStore}

			out, err := runEVMCancelOperation(env.OperationsBundle, deps, input)

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Empty(t, cmp.Diff(tt.want(timelock, scheduled), out))
				for _, id := range scheduled {
					require.Equal(t, input.MCMS != nil, isPending(t, chain, timelock, id))
				}
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}
