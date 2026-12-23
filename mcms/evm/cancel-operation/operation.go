package evmcanceloperation

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	opscontract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations2/contract"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmscontracts "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/contracts/mcms"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcmsevm "github.com/smartcontractkit/mcms/sdk/evm"
	mcmsbindings "github.com/smartcontractkit/mcms/sdk/evm/bindings"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
	"github.com/smartcontractkit/cld-changesets/mcms/evm/internal/gasboost"
)

// OpEVMCancelOperationInput is the input of OpEVMCancelOperation.
type OpEVMCancelOperationInput struct {
	Timelock    common.Address              `json:"timelock"`
	OperationID canceloperation.OperationID `json:"operationId"`
	NoSend      bool                        `json:"noSend"`
	GasLimit    uint64                      `json:"gasLimit,omitempty"`
	GasPrice    uint64                      `json:"gasPrice,omitempty"`
}

func (in OpEVMCancelOperationInput) GasBoostValues() (gasLimit, gasPrice uint64) {
	return in.GasLimit, in.GasPrice
}

func (in OpEVMCancelOperationInput) WithGasBoost(gasLimit, gasPrice uint64) OpEVMCancelOperationInput {
	in.GasLimit = gasLimit
	in.GasPrice = gasPrice

	return in
}

// OpEVMCancelOperation builds the (unsent) RBACTimelock.cancel(id) transaction for MCMS.
var OpEVMCancelOperation = operations.NewOperation(
	"evm-timelock-cancel-operation",
	semver.MustParse("1.0.0"),
	"Builds an RBACTimelock cancel(id) transaction for an MCMS proposal",
	func(b operations.Bundle, deps cldfevm.Chain, in OpEVMCancelOperationInput) (opscontract.WriteOutput, error) {
		err := validateCancelInput(in, deps)
		if err != nil {
			return opscontract.WriteOutput{}, err
		}

		var opts *bind.TransactOpts
		if in.NoSend {
			opts = cldf.SimTransactOpts()
		} else {
			opts = gasboost.CloneTransactOptsWithGas(deps.DeployerKey, in.GasLimit, in.GasPrice)
		}
		if opts == nil {
			return opscontract.WriteOutput{}, fmt.Errorf("failed to build transact opts for chain %d", deps.Selector)
		}
		opts.Context = b.GetContext()

		timelockContract, err := mcmsbindings.NewRBACTimelock(in.Timelock, deps.Client)
		if err != nil {
			return opscontract.WriteOutput{}, fmt.Errorf("get RBACTimelock ABI: %w", err)
		}
		tx, err := timelockContract.Cancel(opts, in.OperationID)
		if err != nil {
			return opscontract.WriteOutput{}, fmt.Errorf("failed to call RBACTimelock.Cancel for operation %s: %w",
				common.Hash(in.OperationID).Hex(), err)
		}

		output := opscontract.WriteOutput{
			ChainSelector: deps.Selector,
			Tx: mcmsevm.NewTransaction(
				in.Timelock,
				tx.Data(),
				big.NewInt(0),
				string(mcmscontracts.RBACTimelock),
				[]string{},
			),
		}

		if !in.NoSend {
			_, err = cldf.ConfirmIfNoErrorWithABI(deps, tx, mcmsbindings.RBACTimelockABI, nil)
			if err != nil {
				return opscontract.WriteOutput{}, fmt.Errorf("failed to confirm \"cancel\" call tx against %s: %w", in.Timelock.Hex(), err)
			}
			b.Logger.Infow("Cancel tx confirmed", "txHash", tx.Hash().Hex(), "timelock", in.Timelock.Hex())

			output.ExecInfo = &opscontract.ExecInfo{Hash: tx.Hash().Hex()}
		}

		return output, nil
	},
)

func validateCancelInput(in OpEVMCancelOperationInput, deps cldfevm.Chain) error {
	if !in.NoSend && deps.DeployerKey == nil {
		return fmt.Errorf("missing deployer key for chain %d", deps.Selector)
	}
	if in.Timelock == (common.Address{}) {
		return errors.New("timelock address must not be zero")
	}
	if in.OperationID == (canceloperation.OperationID{}) {
		return errors.New("operation id must not be zero")
	}

	return nil
}
