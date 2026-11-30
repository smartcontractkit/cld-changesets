package stellardeploy

import (
	"fmt"

	chainsel "github.com/smartcontractkit/chain-selectors"
	mcmsstellar "github.com/smartcontractkit/mcms/sdk/stellar"
	mcmstypes "github.com/smartcontractkit/mcms/types"
	"github.com/stellar/go-stellar-sdk/xdr"

	cldfstellar "github.com/smartcontractkit/chainlink-deployments-framework/chain/stellar"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmscontracts "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/contracts/mcms"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"

	stellardeployment "github.com/smartcontractkit/chainlink-stellar/deployment"
	stellarcre "github.com/smartcontractkit/chainlink-stellar/deployment/cre"

	"github.com/smartcontractkit/cld-changesets/internal/semvers"
)

type deployMCMInput struct {
	ContractType cldf.ContractType `json:"contractType"`
	Config       mcmstypes.Config  `json:"config"`
	Qualifier    string            `json:"qualifier"`
	Label        string            `json:"label"`
}

// opDeployMCM creates one Stellar MCMS through its constructor at its
// deterministic address, or adopts a matching constructed instance there.
var opDeployMCM = operations.NewOperation(
	"op-stellar-deploy-mcm",
	&semvers.V2_0_0,
	"Creates a Stellar MCMS through its constructor or adopts a matching instance",
	deployStellarMCM,
)

func deployStellarMCM(
	b operations.Bundle,
	chain cldfstellar.Chain,
	in deployMCMInput,
) (datastore.AddressRef, error) {
	deployer, err := stellardeployment.NewDeployerFromChain(chain)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf(
			"create Stellar deployer for chain %d: %w",
			chain.Selector,
			err,
		)
	}

	chainID, err := chainsel.StellarChainIdFromSelector(chain.Selector)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf(
			"resolve Stellar chain ID for selector %d: %w",
			chain.Selector,
			err,
		)
	}

	instanceLabel, err := mcmInstanceLabel(in.ContractType)
	if err != nil {
		return datastore.AddressRef{}, err
	}

	constructor := mcmsConstructorInput{
		Owner:         deployer.SignerAddress(),
		ChainID:       chainID,
		Config:        &in.Config,
		InstanceLabel: instanceLabel,
	}
	args, err := mcmsConstructorArgs(constructor)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("build %s constructor arguments: %w", in.ContractType, err)
	}

	wasm, err := stellarcre.Artifact(stellarcre.MCMSWasm)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf(
			"source Stellar MCMS WASM: %w",
			err,
		)
	}

	identity, err := resolveDeploymentIdentity(
		b.GetContext(),
		chain.Client,
		chain.NetworkPassphrase,
		deployer.SignerAddress(),
		in.ContractType,
		in.Qualifier,
		wasm,
	)
	if err != nil {
		return datastore.AddressRef{}, err
	}

	contractID := identity.ContractID
	if identity.Existing {
		b.Logger.Infow(
			"Adopting existing deterministic Stellar MCMS deployment",
			"chainSelector", chain.Selector,
			"contractType", in.ContractType,
			"contractID", contractID,
			"qualifier", in.Qualifier,
		)

		if err = adoptMCMS(b, deployer, contractID, constructor); err != nil {
			return datastore.AddressRef{}, fmt.Errorf("adopt %s at %s: %w", in.ContractType, contractID, err)
		}
	} else {
		if err = createAtIdentity(b, deployer, wasm, identity, args); err != nil {
			return datastore.AddressRef{}, fmt.Errorf("deploy %s: %w", in.ContractType, err)
		}
		if err = verifyMCMSConstructed(b.GetContext(), deployer, contractID, constructor); err != nil {
			return datastore.AddressRef{}, fmt.Errorf("read back %s at %s: %w", in.ContractType, contractID, err)
		}
	}

	return newAddressRef(
		chain.Selector,
		in.ContractType,
		contractID,
		in.Qualifier,
		in.Label,
	), nil
}

// adoptMCMS accepts a constructed MCMS found without a datastore ref. Owner,
// network ID and label must be set as the constructor would set them. A
// drifted signer config is repaired only while the deployer still owns it.
func adoptMCMS(
	b operations.Bundle,
	deployer *stellardeployment.Deployer,
	contractID string,
	want mcmsConstructorInput,
) error {
	state, err := readMCMSState(b.GetContext(), deployer, contractID)
	if err != nil {
		return err
	}
	if err = requireMCMSIdentity(state, want); err != nil {
		return err
	}
	if mcmsConfigEquals(state.Config, want.Config) {
		return nil
	}

	if *state.Owner != deployer.SignerAddress() {
		return fmt.Errorf(
			"config differs but owner %s does not match deployer %s",
			*state.Owner,
			deployer.SignerAddress(),
		)
	}

	if _, err = mcmsstellar.NewConfigurer(deployer).SetConfig(b.GetContext(), contractID, want.Config, true); err != nil {
		return fmt.Errorf("set config: %w", err)
	}

	return nil
}

// createAtIdentity creates the contract through its constructor and checks
// that it landed at the predicted address.
func createAtIdentity(
	b operations.Bundle,
	deployer *stellardeployment.Deployer,
	wasm []byte,
	identity deploymentIdentity,
	args []xdr.ScVal,
) error {
	contractID, err := deployer.DeployContractBytesWithArgs(b.GetContext(), wasm, identity.Salt, args)
	if err != nil {
		return err
	}
	if contractID != identity.ContractID {
		return fmt.Errorf(
			"expected deterministic contract ID %s, got %s",
			identity.ContractID,
			contractID,
		)
	}

	return nil
}

type deployTimelockInput struct {
	MinDelay  uint64 `json:"minDelay"`
	Proposer  string `json:"proposer"`
	Canceller string `json:"canceller"`
	Bypasser  string `json:"bypasser"`
	Qualifier string `json:"qualifier"`
	Label     string `json:"label"`
}

// opDeployTimelock creates the Stellar RBAC timelock through its constructor
// at its deterministic address, or adopts a matching constructed instance
// there.
var opDeployTimelock = operations.NewOperation(
	"op-stellar-deploy-timelock",
	&semvers.V2_0_0,
	"Creates the Stellar RBAC timelock through its constructor or adopts a matching instance",
	deployStellarTimelock,
)

func deployStellarTimelock(
	b operations.Bundle,
	chain cldfstellar.Chain,
	in deployTimelockInput,
) (datastore.AddressRef, error) {
	deployer, err := stellardeployment.NewDeployerFromChain(chain)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf(
			"create Stellar deployer for chain %d: %w",
			chain.Selector,
			err,
		)
	}

	constructor := timelockRoleTopology(in.MinDelay, in.Proposer, in.Canceller, in.Bypasser)
	args, err := timelockConstructorArgs(constructor)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("build timelock constructor arguments: %w", err)
	}

	wasm, err := stellarcre.Artifact(stellarcre.TimelockWasm)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf(
			"source Stellar timelock WASM: %w",
			err,
		)
	}

	identity, err := resolveDeploymentIdentity(
		b.GetContext(),
		chain.Client,
		chain.NetworkPassphrase,
		deployer.SignerAddress(),
		mcmscontracts.RBACTimelock,
		in.Qualifier,
		wasm,
	)
	if err != nil {
		return datastore.AddressRef{}, err
	}

	contractID := identity.ContractID
	if identity.Existing {
		b.Logger.Infow(
			"Adopting existing deterministic Stellar timelock deployment",
			"chainSelector", chain.Selector,
			"contractID", contractID,
			"qualifier", in.Qualifier,
		)
	} else if err = createAtIdentity(b, deployer, wasm, identity, args); err != nil {
		return datastore.AddressRef{}, fmt.Errorf("deploy timelock: %w", err)
	}

	if err = requireTimelockConstructed(b.GetContext(), deployer, contractID, constructor); err != nil {
		return datastore.AddressRef{}, fmt.Errorf("read back timelock at %s: %w", contractID, err)
	}

	return newAddressRef(
		chain.Selector,
		mcmscontracts.RBACTimelock,
		contractID,
		in.Qualifier,
		in.Label,
	), nil
}
