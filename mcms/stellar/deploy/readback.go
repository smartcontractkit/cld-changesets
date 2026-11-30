package stellardeploy

import (
	"context"
	"errors"
	"fmt"
	"slices"

	mcmsstellar "github.com/smartcontractkit/mcms/sdk/stellar"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-stellar/bindings"
	mcmsbindings "github.com/smartcontractkit/chainlink-stellar/bindings/contracts/mcms"
	timelockbindings "github.com/smartcontractkit/chainlink-stellar/bindings/contracts/timelock"
)

// Timelock role symbols from the Timelock contract.
const (
	timelockRoleAdmin     = "ADMIN"
	timelockRoleProposer  = "PROPOSER"
	timelockRoleCanceller = "CANCELLER"
	timelockRoleBypasser  = "BYPASSER"
)

type mcmsState struct {
	Owner         *string
	NetworkID     [32]byte
	InstanceLabel string
	Config        *mcmstypes.Config
}

// readMCMSState reads every MCMS constructor field through simulation.
func readMCMSState(ctx context.Context, invoker bindings.Invoker, contractID string) (mcmsState, error) {
	inspector := mcmsstellar.NewInspectorFromInvoker(invoker)

	owner, err := inspector.GetOwner(ctx, contractID)
	if err != nil {
		return mcmsState{}, fmt.Errorf("read owner: %w", err)
	}

	networkID, err := inspector.GetChainNetworkID(ctx, contractID)
	if err != nil {
		return mcmsState{}, fmt.Errorf("read chain network ID: %w", err)
	}

	label, err := mcmsbindings.NewMcmsClient(invoker, contractID).GetInstanceLabel(ctx)
	if err != nil {
		return mcmsState{}, fmt.Errorf("read instance label: %w", err)
	}

	config, err := inspector.GetConfig(ctx, contractID)
	if err != nil {
		return mcmsState{}, fmt.Errorf("read config: %w", err)
	}

	return mcmsState{
		Owner:         owner,
		NetworkID:     networkID,
		InstanceLabel: label,
		Config:        config,
	}, nil
}

// requireMCMSIdentity checks the fields no later call can change: a set owner,
// the network ID, and the instance label.
func requireMCMSIdentity(state mcmsState, want mcmsConstructorInput) error {
	if state.Owner == nil {
		return errors.New("owner is unset")
	}

	wantNetworkID, err := stellarNetworkID(want.ChainID)
	if err != nil {
		return err
	}
	if state.NetworkID != wantNetworkID {
		return fmt.Errorf("chain network ID is %x, expected %x", state.NetworkID, wantNetworkID)
	}

	if state.InstanceLabel != want.InstanceLabel {
		return fmt.Errorf("instance label is %q, expected %q", state.InstanceLabel, want.InstanceLabel)
	}

	return nil
}

// verifyMCMSConstructed reads the MCMS and checks that every field matches the
// constructor input.
func verifyMCMSConstructed(
	ctx context.Context,
	invoker bindings.Invoker,
	contractID string,
	want mcmsConstructorInput,
) error {
	state, err := readMCMSState(ctx, invoker, contractID)
	if err != nil {
		return err
	}
	if err = requireMCMSIdentity(state, want); err != nil {
		return err
	}

	if *state.Owner != want.Owner {
		return fmt.Errorf("owner is %s, expected %s", *state.Owner, want.Owner)
	}

	if !mcmsConfigEquals(state.Config, want.Config) {
		return errors.New("signer config differs from the constructor config")
	}

	return nil
}

func mcmsConfigEquals(got *mcmstypes.Config, want *mcmstypes.Config) bool {
	return got != nil && want != nil && want.Equals(got)
}

// requireTimelockConstructed checks the minimum delay and every role's members:
// ADMIN must be the contract alone and the other roles exactly the input.
func requireTimelockConstructed(
	ctx context.Context,
	invoker bindings.Invoker,
	contractID string,
	want timelockConstructorInput,
) error {
	client := timelockbindings.NewTimelockClient(invoker, contractID)

	minDelay, err := client.GetMinDelay(ctx)
	if err != nil {
		return fmt.Errorf("read minimum delay: %w", err)
	}
	if minDelay != want.MinDelay {
		return fmt.Errorf("minimum delay is %d, expected %d", minDelay, want.MinDelay)
	}

	for _, role := range []struct {
		name    string
		members []string
	}{
		{name: timelockRoleAdmin, members: []string{contractID}},
		{name: timelockRoleProposer, members: want.Proposers},
		{name: timelockRoleCanceller, members: want.Cancellers},
		{name: timelockRoleBypasser, members: want.Bypassers},
	} {
		got, err := timelockRoleMembers(ctx, client, role.name)
		if err != nil {
			return fmt.Errorf("read %s members: %w", role.name, err)
		}
		if !slices.Equal(sortedUnique(got), sortedUnique(role.members)) {
			return fmt.Errorf("%s members are %v, expected %v", role.name, got, role.members)
		}
	}

	return nil
}

func timelockRoleMembers(ctx context.Context, client *timelockbindings.TimelockClient, role string) ([]string, error) {
	count, err := client.GetRoleMemberCount(ctx, role)
	if err != nil {
		return nil, err
	}

	members := make([]string, 0, count)
	for i := range count {
		member, err := client.GetRoleMember(ctx, role, i)
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}

	return members, nil
}

func sortedUnique(addresses []string) []string {
	out := slices.Clone(addresses)
	slices.Sort(out)

	return slices.Compact(out)
}
