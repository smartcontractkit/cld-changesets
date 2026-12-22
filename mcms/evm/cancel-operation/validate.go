package evmcanceloperation

import (
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

func validateEVMChains(env cldf.Environment, chains []canceloperation.SeqInput) error {
	for _, in := range chains {
		evmChain, ok := env.BlockChains.EVMChains()[in.ChainSelector]
		if !ok {
			return fmt.Errorf("EVM chain %d not found in environment", in.ChainSelector)
		}
		if evmChain.DeployerKey == nil && in.MCMS == nil {
			return fmt.Errorf("no deployer key configured for EVM chain %d, and no MCMS input provided", in.ChainSelector)
		}
		if _, err := timelockAddress(env, in); err != nil {
			return err
		}
		if err := validateMCMSRef(env, in); err != nil {
			return err
		}
	}

	return nil
}

// timelockAddress resolves the chain's Timelock from the datastore using the MCMS qualifier.
func timelockAddress(env cldf.Environment, in canceloperation.SeqInput) (common.Address, error) {
	reader, ok := cldf.GetMCMSReaderRegistry().Get(chainselectors.FamilyEVM)
	if !ok {
		return common.Address{}, fmt.Errorf("no MCMS reader registered for family %q", chainselectors.FamilyEVM)
	}

	ref, err := reader.GetTimelockRef(env, in.ChainSelector, cldf.MCMSTimelockProposalInput{Qualifier: in.Qualifier})
	if err != nil {
		return common.Address{}, fmt.Errorf("timelock not present on chain %d: %w", in.ChainSelector, err)
	}
	addr, err := parseEVMAddress(ref.Address)
	if err != nil {
		return common.Address{}, fmt.Errorf("invalid timelock ref on chain %d: %w", in.ChainSelector, err)
	}

	return addr, nil
}

// validateMCMSRef checks the MCMS contract that executes the given timelock action is present.
func validateMCMSRef(env cldf.Environment, in canceloperation.SeqInput) error {
	if in.MCMS == nil {
		return nil
	}

	reader, ok := cldf.GetMCMSReaderRegistry().Get(chainselectors.FamilyEVM)
	if !ok {
		return fmt.Errorf("no MCMS reader registered for family %q", chainselectors.FamilyEVM)
	}
	mcmsRef, err := reader.GetMCMSRef(env, in.ChainSelector, *in.MCMS)
	if err != nil {
		return fmt.Errorf("mcm not present on chain %d: %w", in.ChainSelector, err)
	}
	_, err = parseEVMAddress(mcmsRef.Address)
	if err != nil {
		return fmt.Errorf("invalid mcm ref on chain %d: %w", in.ChainSelector, err)
	}
	timelockRef, err := reader.GetTimelockRef(env, in.ChainSelector, *in.MCMS)
	if err != nil {
		return fmt.Errorf("timelock not present on chain %d: %w", in.ChainSelector, err)
	}
	_, err = parseEVMAddress(timelockRef.Address)
	if err != nil {
		return fmt.Errorf("invalid Timelock ref on chain %d: %w", in.ChainSelector, err)
	}

	return nil
}

func parseEVMAddress(raw string) (common.Address, error) {
	if !common.IsHexAddress(raw) {
		return common.Address{}, fmt.Errorf("address %q is not a valid EVM address", raw)
	}
	addr := common.HexToAddress(raw)
	if addr == (common.Address{}) {
		return common.Address{}, errors.New("address must not be zero")
	}

	return addr, nil
}
