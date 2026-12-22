package evmcanceloperation

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/require"

	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	opscontract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations2/contract"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcmsbindings "github.com/smartcontractkit/mcms/sdk/evm/bindings"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

type Report = operations.Report[OpEVMCancelOperationInput, opscontract.WriteOutput]

func TestOpEVMCancelOperation(t *testing.T) {
	t.Parallel()

	selector := chainselectors.TEST_90000001.Selector
	unscheduledID := canceloperation.OperationID{0: 0xde}
	abi, err := mcmsbindings.RBACTimelockMetaData.GetAbi()
	require.NoError(t, err)

	defaultSetup := func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, canceloperation.OperationID) {
		t.Helper()
		rt := newEVMRuntime(t, selector)
		env := rt.Environment()
		chain := env.BlockChains.EVMChains()[selector]
		timelock := timelockFromEnv(t, env, selector)
		scheduled := scheduleOperation(t, chain, timelock, 1)
		return env, chain, timelock, scheduled //nolint:nlreturn
	}

	tests := []struct {
		name    string
		input   func(common.Address, canceloperation.OperationID) OpEVMCancelOperationInput
		setup   func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, canceloperation.OperationID)
		want    func(common.Address, canceloperation.OperationID) Report
		wantErr string
	}{
		{
			name: "noSend builds the transaction without sending it",
			input: func(timelock common.Address, scheduled canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{Timelock: timelock, OperationID: scheduled, NoSend: true}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, operationID canceloperation.OperationID) Report {
				payload, err := abi.Pack("cancel", operationID)
				require.NoError(t, err)

				return Report{
					ID: "00000000-0000-0000-0000-000000000000", // placeholder
					Def: operations.Definition{
						ID:          "evm-timelock-cancel-operation",
						Version:     semver.MustParse("1.0.0"),
						Description: "Builds an RBACTimelock cancel(id) transaction for an MCMS proposal",
					},
					Output: opscontract.WriteOutput{
						ChainSelector: selector,
						ExecInfo:      nil,
						Tx: mcmstypes.Transaction{
							OperationMetadata: mcmstypes.OperationMetadata{
								ContractType: "RBACTimelock",
								Tags:         []string{},
							},
							To:               timelock.Hex(),
							Data:             payload,
							AdditionalFields: []byte(`{"value":0}`),
						},
					},
					Input: OpEVMCancelOperationInput{
						Timelock:    timelock,
						OperationID: operationID,
						NoSend:      true,
					},
					Timestamp: new(time.Now()),
				}
			},
		},
		{
			name: "send cancels the operation on-chain",
			input: func(timelock common.Address, scheduled canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{Timelock: timelock, OperationID: scheduled, GasLimit: 50000, GasPrice: 1e9}
			},
			setup: defaultSetup,
			want: func(timelock common.Address, operationID canceloperation.OperationID) Report {
				payload, err := abi.Pack("cancel", operationID)
				require.NoError(t, err)

				return Report{
					ID: "00000000-0000-0000-0000-000000000000", // placeholder
					Def: operations.Definition{
						ID:          "evm-timelock-cancel-operation",
						Version:     semver.MustParse("1.0.0"),
						Description: "Builds an RBACTimelock cancel(id) transaction for an MCMS proposal",
					},
					Output: opscontract.WriteOutput{
						ChainSelector: selector,
						ExecInfo:      &opscontract.ExecInfo{Hash: "0x8e82a06de9bcbe98772f4604ca28ce163ccac1317d55f855af16d04f44ff7729"},
						Tx: mcmstypes.Transaction{
							OperationMetadata: mcmstypes.OperationMetadata{
								ContractType: "RBACTimelock",
								Tags:         []string{},
							},
							To:               timelock.Hex(),
							Data:             payload,
							AdditionalFields: []byte(`{"value":0}`),
						},
					},
					Input: OpEVMCancelOperationInput{
						Timelock:    timelock,
						OperationID: operationID,
						NoSend:      false,
						GasLimit:    50000,
						GasPrice:    1e9,
					},
					Timestamp: new(time.Now()),
				}
			},
		},
		{
			name: "send fails for an operation that is not pending",
			input: func(timelock common.Address, _ canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{Timelock: timelock, OperationID: unscheduledID}
			},
			setup:   defaultSetup,
			wantErr: "failed to call RBACTimelock.Cancel for operation " + common.Hash(unscheduledID).Hex(),
		},
		{
			name: "missing deployer key when sending",
			input: func(timelock common.Address, scheduled canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{Timelock: timelock, OperationID: scheduled}
			},
			setup: func(t *testing.T) (cldf.Environment, cldfevm.Chain, common.Address, canceloperation.OperationID) {
				t.Helper()
				env, chain, timelock, opID := defaultSetup(t)
				chain.DeployerKey = nil
				return env, chain, timelock, opID //nolint:nlreturn
			},
			wantErr: fmt.Sprintf("missing deployer key for chain %d", selector),
		},
		{
			name: "zero timelock",
			input: func(_ common.Address, scheduled canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{OperationID: scheduled, NoSend: true}
			},
			setup:   defaultSetup,
			wantErr: "timelock address must not be zero",
		},
		{
			name: "zero operation id",
			input: func(timelock common.Address, _ canceloperation.OperationID) OpEVMCancelOperationInput {
				return OpEVMCancelOperationInput{Timelock: timelock, NoSend: true}
			},
			setup:   defaultSetup,
			wantErr: "operation id must not be zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env, chain, timelock, opID := tt.setup(t)
			input := tt.input(timelock, opID)

			report, err := operations.ExecuteOperation(env.OperationsBundle, OpEVMCancelOperation, chain, input)

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Empty(t, cmp.Diff(tt.want(timelock, opID), report,
					compareReportID, compareReportTimestamp))
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

var compareReportID = cmp.FilterPath(func(p cmp.Path) bool {
	return p.String() == "ID"
}, cmp.Comparer(func(x, y string) bool {
	_, errX := uuid.Parse(x)
	_, errY := uuid.Parse(y)
	return errX == nil && errY == nil //nolint:nlreturn
}))

var compareReportTimestamp = cmp.FilterPath(func(p cmp.Path) bool {
	return p.String() == "Timestamp"
}, cmpopts.EquateApproxTime(10*time.Second))
