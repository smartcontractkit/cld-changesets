package evmcanceloperation

import (
	"fmt"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmslib "github.com/smartcontractkit/mcms"
	mcmsbindings "github.com/smartcontractkit/mcms/sdk/evm/bindings"
	mcmstypes "github.com/smartcontractkit/mcms/types"
	"github.com/stretchr/testify/require"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

func TestChangeset_Apply(t *testing.T) {
	t.Parallel()

	selector := chainselectors.TEST_90000001.Selector
	validUntil := uint32(time.Now().Add(2 * time.Hour).UTC().Unix()) //nolint:gosec // test timestamp
	unscheduledID := canceloperation.OperationID{31: 0xff}
	proposerAddress := "0xc923d7F0984d161F1f319814B75EC0e3fe9c46b3"
	bypasserAddress := "0x1C61cD85Cd0Db00d801bCE101104E5E01aD29593" //nolint:gosec // contract address, not a credential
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
		}
		return env, chain, timelock, scheduled //nolint:nlreturn
	}

	tests := []struct {
		name    string
		input   func(common.Address, []canceloperation.OperationID) canceloperation.Input
		setup   func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, []canceloperation.OperationID)
		want    func(common.Address, []canceloperation.OperationID) cldf.ChangesetOutput
		wantErr string
	}{
		{
			name: "MCMS schedule",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.Input {
				return canceloperation.Input{
					MCMS: &cldf.MCMSTimelockProposalInput{TimelockAction: mcmstypes.TimelockActionSchedule, ValidUntil: validUntil},
					Cfg: []canceloperation.ChainCancelOperationInput{{
						ChainSelector: selector,
						OperationIDs:  []string{scheduled[0].Hex(), scheduled[1].Hex()},
					}},
				}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, scheduled []canceloperation.OperationID) cldf.ChangesetOutput {
				return cldf.ChangesetOutput{
					MCMSTimelockProposals: []mcmslib.TimelockProposal{{
						Version:    "v1",
						Kind:       mcmstypes.KindTimelockProposal,
						ValidUntil: validUntil,
						ChainMetadata: map[mcmstypes.ChainSelector]mcmstypes.ChainMetadata{
							mcmstypes.ChainSelector(selector): {StartingOpCount: 0, MCMAddress: proposerAddress},
						},
						Action: mcmstypes.TimelockActionSchedule,
						TimelockAddresses: map[mcmstypes.ChainSelector]string{
							mcmstypes.ChainSelector(selector): timelock.Hex(),
						},
						// One batch operation per operation id, in input order (not merged).
						Operations: []mcmstypes.BatchOperation{
							cancelBatchOp(timelock, scheduled[0]),
							cancelBatchOp(timelock, scheduled[1]),
						},
					}},
				}
			},
		},
		{
			name: "MCMS bypass",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.Input {
				return canceloperation.Input{
					MCMS: &cldf.MCMSTimelockProposalInput{TimelockAction: mcmstypes.TimelockActionBypass, ValidUntil: validUntil},
					Cfg: []canceloperation.ChainCancelOperationInput{{
						ChainSelector: selector,
						OperationIDs:  []string{scheduled[0].Hex(), scheduled[1].Hex()},
					}},
				}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, scheduled []canceloperation.OperationID) cldf.ChangesetOutput {
				return cldf.ChangesetOutput{
					MCMSTimelockProposals: []mcmslib.TimelockProposal{{
						Version:    "v1",
						Kind:       mcmstypes.KindTimelockProposal,
						ValidUntil: validUntil,
						ChainMetadata: map[mcmstypes.ChainSelector]mcmstypes.ChainMetadata{
							mcmstypes.ChainSelector(selector): {StartingOpCount: 0, MCMAddress: bypasserAddress},
						},
						Action: mcmstypes.TimelockActionBypass,
						TimelockAddresses: map[mcmstypes.ChainSelector]string{
							mcmstypes.ChainSelector(selector): timelock.Hex(),
						},
						Operations: []mcmstypes.BatchOperation{
							cancelBatchOp(timelock, scheduled[0]),
							cancelBatchOp(timelock, scheduled[1]),
						},
					}},
				}
			},
		},
		{
			name: "without MCMS cancels the operations on-chain",
			input: func(_ common.Address, scheduled []canceloperation.OperationID) canceloperation.Input {
				return canceloperation.Input{
					Cfg: []canceloperation.ChainCancelOperationInput{{
						ChainSelector: selector,
						OperationIDs:  []string{scheduled[0].Hex(), scheduled[1].Hex()},
					}},
				}
			},
			setup: defaultSetup,
			want: func(common.Address, []canceloperation.OperationID) cldf.ChangesetOutput {
				return cldf.ChangesetOutput{MCMSTimelockProposals: []mcmslib.TimelockProposal{}}
			},
		},
		{
			name: "without MCMS, operation is not pending",
			input: func(common.Address, []canceloperation.OperationID) canceloperation.Input {
				return canceloperation.Input{
					Cfg: []canceloperation.ChainCancelOperationInput{{
						ChainSelector: selector,
						OperationIDs:  []string{unscheduledID.Hex()},
					}},
				}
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

			out, err := canceloperation.Changeset{}.Apply(env, input)

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Empty(t, cmp.Diff(tt.want(timelock, scheduled), out,
					cmpopts.IgnoreFields(cldf.ChangesetOutput{}, "DataStore"),
					cmpopts.IgnoreUnexported(mcmslib.BaseProposal{})))
				for _, id := range scheduled {
					require.Equal(t, input.MCMS != nil, isPending(t, chain, timelock, id))
				}
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestChangeset_VerifyPreconditions(t *testing.T) {
	t.Parallel()

	selector := chainselectors.TEST_90000001.Selector
	rt := newEVMRuntime(t, selector)
	env := rt.Environment()
	ids := []string{canceloperation.OperationID{0: 0x01}.Hex()}
	validUntil := uint32(time.Now().Add(2 * time.Hour).UTC().Unix()) //nolint:gosec // test timestamp

	tests := []struct {
		name    string
		input   canceloperation.Input
		wantErr string
	}{
		{
			name: "valid",
			input: canceloperation.Input{
				Cfg: []canceloperation.ChainCancelOperationInput{{ChainSelector: selector, OperationIDs: ids}},
			},
		},
		{
			name: "target timelock not in datastore",
			input: canceloperation.Input{
				Cfg: []canceloperation.ChainCancelOperationInput{
					{ChainSelector: selector, Qualifier: "unknown-qualifier", OperationIDs: ids},
				},
			},
			wantErr: fmt.Sprintf("family evm: timelock not present on chain %d: no address ref matched query:", selector),
		},
		{
			name: "MCMS qualifier not in datastore",
			input: canceloperation.Input{
				MCMS: &cldf.MCMSTimelockProposalInput{
					TimelockAction: mcmstypes.TimelockActionBypass,
					ValidUntil:     validUntil,
					Qualifier:      "unknown-qualifier",
				},
				Cfg: []canceloperation.ChainCancelOperationInput{{ChainSelector: selector, OperationIDs: ids}},
			},
			wantErr: fmt.Sprintf("family evm: mcm not present on chain %d: no address ref matched query:", selector),
		},
		{
			name: "chain not in environment",
			input: canceloperation.Input{
				Cfg: []canceloperation.ChainCancelOperationInput{
					{ChainSelector: chainselectors.TEST_90000002.Selector, OperationIDs: ids},
				},
			},
			wantErr: "not found in environment",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := canceloperation.Changeset{}.VerifyPreconditions(env, tt.input)

			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}
