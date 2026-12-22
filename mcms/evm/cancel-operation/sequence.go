package evmcanceloperation

import (
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	opscontract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations2/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/changeset/sequenceutils"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
	"github.com/smartcontractkit/cld-changesets/mcms/evm/internal/gasboost"
)

var seqCancelOperation = operations.NewSequence(
	"seq-evm-cancel-operation",
	semver.MustParse("1.0.0"),
	"Cancels RBACTimelock operations on EVM chains, one batch operation per operation id",
	runEVMCancelOperation,
)

func runEVMCancelOperation(
	b operations.Bundle,
	deps canceloperation.Deps,
	in canceloperation.SeqInput,
) (sequenceutils.OnChainOutput, error) {
	chain, ok := deps.BlockChains.EVMChains()[in.ChainSelector]
	if !ok {
		return sequenceutils.OnChainOutput{}, fmt.Errorf("EVM chain %d not found in environment", in.ChainSelector)
	}

	timelock, err := timelockAddress(canceloperation.EnvFromDeps(deps), in)
	if err != nil {
		return sequenceutils.OnChainOutput{}, err
	}

	batchOps := make([]mcmstypes.BatchOperation, 0, len(in.OperationIDs))
	for _, opID := range in.OperationIDs {
		report, exerr := operations.ExecuteOperation(
			b,
			OpEVMCancelOperation,
			chain,
			OpEVMCancelOperationInput{Timelock: timelock, OperationID: opID, NoSend: in.MCMS != nil},
			gasboost.RetryWithGasBoost[OpEVMCancelOperationInput](in.GasBoostConfig),
			operations.WithIdempotencyKey[OpEVMCancelOperationInput, cldfevm.Chain](
				fmt.Sprintf("%d:%s:%s", chain.Selector, timelock.Hex(), common.Hash(opID).Hex()),
			),
		)
		if exerr != nil {
			return sequenceutils.OnChainOutput{}, fmt.Errorf("chain %d operation %s: %w",
				in.ChainSelector, common.Hash(opID).Hex(), exerr)
		}

		if in.MCMS == nil {
			if report.Output.Executed() {
				b.Logger.Infow("Timelock operation cancelled", "chainSelector", chain.Selector, "operationID",
					common.Hash(opID).Hex(), "timelock", timelock.Hex(), "txHash", report.Output.ExecInfo.Hash)
			}
		} else {
			// One batch per operation id, so each cancellation can be executed independently.
			batch, berr := opscontract.NewBatchOperationFromWrites([]opscontract.WriteOutput{report.Output})
			if berr != nil {
				return sequenceutils.OnChainOutput{}, berr
			}
			batchOps = append(batchOps, batch)
		}
	}

	if in.MCMS == nil {
		return sequenceutils.OnChainOutput{}, nil
	}

	return sequenceutils.OnChainOutput{BatchOps: batchOps}, nil
}
