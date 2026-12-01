package stellardeploy

import (
	"errors"
	"fmt"

	chainsel "github.com/smartcontractkit/chain-selectors"
	mcmsstellar "github.com/smartcontractkit/mcms/sdk/stellar"
	mcmstypes "github.com/smartcontractkit/mcms/types"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/xdr"

	mcmsbindings "github.com/smartcontractkit/chainlink-stellar/bindings/contracts/mcms"
	timelockbindings "github.com/smartcontractkit/chainlink-stellar/bindings/contracts/timelock"
)

const maxInstanceLabelLength = 32

type mcmsConstructorInput struct {
	Owner         string
	ChainID       string
	Config        *mcmstypes.Config
	InstanceLabel string
}

// mcmsConstructorArgs validates in and encodes the MCMS constructor arguments.
func mcmsConstructorArgs(in mcmsConstructorInput) ([]xdr.ScVal, error) {
	if in.Owner == "" {
		return nil, errors.New("stellar MCMS owner is empty")
	}

	if in.Config == nil {
		return nil, errors.New("stellar MCMS config is nil")
	}

	if in.InstanceLabel == "" {
		return nil, errors.New("stellar MCMS instance label is empty")
	}
	if len(in.InstanceLabel) > maxInstanceLabelLength {
		return nil, fmt.Errorf(
			"stellar MCMS instance label %q exceeds %d bytes",
			in.InstanceLabel,
			maxInstanceLabelLength,
		)
	}

	if err := in.Config.Validate(); err != nil {
		return nil, fmt.Errorf("validate stellar MCMS config: %w", err)
	}

	networkID, err := stellarNetworkID(in.ChainID)
	if err != nil {
		return nil, err
	}

	signerAddresses, signerGroups, groupQuorums, groupParents, err := mcmsstellar.ConfigToSetConfigInputs(in.Config)
	if err != nil {
		return nil, fmt.Errorf("convert stellar MCMS config: %w", err)
	}

	args, err := mcmsbindings.ConstructorArgs(
		in.Owner,
		networkID,
		signerAddresses,
		signerGroups,
		groupQuorums,
		groupParents,
		in.InstanceLabel,
	)
	if err != nil {
		return nil, fmt.Errorf("encode stellar MCMS constructor arguments: %w", err)
	}

	return args, nil
}

// stellarNetworkID is the MCMS chain network ID: the SHA-256 of the network
// passphrase.
func stellarNetworkID(chainID string) ([32]byte, error) {
	if chainID == "" {
		return [32]byte{}, errors.New("stellar MCMS chain ID is empty")
	}

	networkPassphrase, err := chainsel.StellarPassphraseFromChainId(chainID)
	if err != nil {
		return [32]byte{}, fmt.Errorf(
			"get stellar network passphrase from chain ID %q: %w",
			chainID,
			err,
		)
	}

	return network.ID(networkPassphrase), nil
}

type timelockConstructorInput struct {
	MinDelay   uint64
	Proposers  []string
	Cancellers []string
	Bypassers  []string
}

func timelockRoleTopology(minDelay uint64, proposer, canceller, bypasser string) timelockConstructorInput {
	return timelockConstructorInput{
		MinDelay:   minDelay,
		Proposers:  []string{proposer},
		Cancellers: []string{proposer, canceller, bypasser},
		Bypassers:  []string{bypasser},
	}
}

// timelockConstructorArgs validates in and encodes the Timelock constructor
// arguments.
func timelockConstructorArgs(in timelockConstructorInput) ([]xdr.ScVal, error) {
	if err := validateTimelockRoleAddresses("proposers", in.Proposers); err != nil {
		return nil, err
	}
	if err := validateTimelockRoleAddresses("cancellers", in.Cancellers); err != nil {
		return nil, err
	}
	if err := validateTimelockRoleAddresses("bypassers", in.Bypassers); err != nil {
		return nil, err
	}

	args, err := timelockbindings.ConstructorArgs(
		in.MinDelay,
		in.Proposers,
		in.Cancellers,
		in.Bypassers,
	)
	if err != nil {
		return nil, fmt.Errorf("encode stellar timelock constructor arguments: %w", err)
	}

	return args, nil
}

func validateTimelockRoleAddresses(role string, addresses []string) error {
	if len(addresses) == 0 {
		return fmt.Errorf("stellar timelock constructor: %s are empty", role)
	}

	seen := make(map[string]struct{}, len(addresses))
	for i, address := range addresses {
		if address == "" {
			return fmt.Errorf(
				"stellar timelock constructor: %s[%d] is empty",
				role,
				i,
			)
		}
		if _, exists := seen[address]; exists {
			return fmt.Errorf(
				"stellar timelock constructor: %s contains duplicate address %q",
				role,
				address,
			)
		}
		seen[address] = struct{}{}
	}

	return nil
}
