package canceloperation

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/samber/lo"
	chainselectors "github.com/smartcontractkit/chain-selectors"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-deployments-framework/changeset/sequenceutils"
	cldfdatastore "github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
)

var _ cldf.ChangeSetV2[Input] = Changeset{}

// Changeset cancels scheduled Timelock operations across configured chains by building
// an MCMS cancel proposal with one batch operation per operation id.
type Changeset struct{}

func (Changeset) VerifyPreconditions(env cldf.Environment, input Input) error {
	if env.DataStore == nil {
		return errors.New("datastore is required for cancel-operation")
	}
	if input.MCMS != nil {
		err := input.MCMS.Validate()
		if err != nil {
			return fmt.Errorf("invalid MCMS timelock proposal input: %w", err)
		}
		if input.MCMS.TimelockAction == mcmstypes.TimelockActionCancel {
			return errors.New("cancel-operation does not support the \"cancel\" timelock action")
		}
	}
	if len(input.Cfg) == 0 {
		return errors.New("no operations to cancel provided")
	}

	duplSelectors := lo.FindDuplicatesBy(input.Cfg, func(i ChainCancelOperationInput) uint64 { return i.ChainSelector })
	if len(duplSelectors) > 0 {
		return fmt.Errorf("duplicate chain selectors in input: %v", duplSelectors[0].ChainSelector)
	}
	for _, chainCfg := range input.Cfg {
		ids, err := lo.MapErr(chainCfg.OperationIDs, func(o string, _ int) (OperationID, error) { return ParseOperationID(o) })
		if err != nil {
			return fmt.Errorf("invalid operation id for chain selector %d: %w", chainCfg.ChainSelector, err)
		}
		duplOperationIDs := lo.FindDuplicates(ids)
		if len(duplOperationIDs) > 0 {
			return fmt.Errorf("duplicate operation ids in input for chain %d: %v", chainCfg.ChainSelector, duplOperationIDs[0].Hex())
		}
	}

	seqInputs, err := toSeqInputs(input)
	if err != nil {
		return err
	}
	byFamily, err := groupByFamily(seqInputs)
	if err != nil {
		return err
	}
	for _, family := range slices.Sorted(slices.Values(lo.Keys(byFamily))) {
		err = Registry.VerifyForFamily(family, env, byFamily[family])
		if err != nil {
			return err
		}
	}

	return nil
}

func (Changeset) Apply(env cldf.Environment, input Input) (cldf.ChangesetOutput, error) {
	seqInputs, err := toSeqInputs(input)
	if err != nil {
		return buildOutput(env, input.MCMS, sequenceutils.OnChainOutput{}, err)
	}

	deps := Deps{
		BlockChains: env.BlockChains,
		DataStore:   env.DataStore,
	}

	var agg sequenceutils.OnChainOutput
	for _, seqInput := range seqInputs {
		seq, seqErr := Registry.SequenceForChainSelector(seqInput.ChainSelector)
		if seqErr != nil {
			return buildOutput(env, input.MCMS, agg, fmt.Errorf("chain selector %d: %w", seqInput.ChainSelector, seqErr))
		}

		var mergeErr error
		agg, mergeErr = sequenceutils.ExecuteOnChainSequenceAndMerge(env.OperationsBundle, deps, seq, seqInput, agg)
		if mergeErr != nil {
			return buildOutput(env, input.MCMS, agg, mergeErr)
		}
	}

	return buildOutput(env, input.MCMS, agg, nil)
}

func buildOutput(
	env cldf.Environment,
	mcmsInput *cldf.MCMSTimelockProposalInput,
	agg sequenceutils.OnChainOutput,
	err error,
) (cldf.ChangesetOutput, error) {
	ds := cldfdatastore.NewMemoryDataStore()
	metaErr := ds.WriteMetadata(agg.Metadata)
	if metaErr != nil {
		return cldf.ChangesetOutput{DataStore: ds},
			fmt.Errorf("write metadata to datastore: %w", metaErr)
	}

	partialOutput := cldf.ChangesetOutput{DataStore: ds}
	if err != nil {
		return partialOutput, err
	}

	builder := cldf.NewOutputBuilder(env, ds)
	if mcmsInput != nil {
		builder = builder.WithTimelockProposal(*mcmsInput, agg.BatchOps, cldf.WithoutMergeBatchOpsPerChain())
	}

	out, buildErr := builder.Build()
	if buildErr != nil {
		return out, fmt.Errorf("build changeset output: %w", buildErr)
	}

	if mcmsInput != nil && len(out.MCMSTimelockProposals) > 0 {
		env.Logger.Infow("CancelOperation proposal created", "proposalCount", len(out.MCMSTimelockProposals))
	}

	return out, nil
}

// toSeqInputs validates the per-chain entries and converts them to sequence inputs,
// ordered by chain selector.
func toSeqInputs(input Input) ([]SeqInput, error) {
	seqInputs, err := lo.MapErr(input.Cfg, func(entry ChainCancelOperationInput, _ int) (SeqInput, error) {
		if len(entry.OperationIDs) == 0 {
			return SeqInput{}, fmt.Errorf("chain %d: no operation ids provided", entry.ChainSelector)
		}
		ids, err := lo.MapErr(entry.OperationIDs, func(o string, _ int) (OperationID, error) { return ParseOperationID(o) })
		if err != nil {
			return SeqInput{}, fmt.Errorf("chain %d: failed to parse operation id: %w", entry.ChainSelector, err)
		}

		return SeqInput{
			ChainSelector:  entry.ChainSelector,
			Qualifier:      entry.Qualifier,
			OperationIDs:   ids,
			MCMS:           input.MCMS,
			GasBoostConfig: input.GasBoostConfig,
		}, nil
	})
	if err != nil {
		return nil, err
	}

	slices.SortFunc(seqInputs, func(a, b SeqInput) int { return cmp.Compare(a.ChainSelector, b.ChainSelector) })

	return seqInputs, nil
}

func groupByFamily(seqInputs []SeqInput) (map[string][]SeqInput, error) {
	return lo.GroupByErr(seqInputs, func(in SeqInput) (string, error) {
		return chainselectors.GetSelectorFamily(in.ChainSelector)
	})
}
