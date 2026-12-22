package evmcanceloperation_test

import (
	"testing"

	chainselectors "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/require"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
	evmcanceloperation "github.com/smartcontractkit/cld-changesets/mcms/evm/cancel-operation"
)

func TestRegistration(t *testing.T) {
	t.Parallel()

	reg := evmcanceloperation.Registration()
	require.Equal(t, chainselectors.FamilyEVM, reg.Family)
	require.NotNil(t, reg.Sequence)
	require.NotNil(t, reg.Verify)
}

func TestRegistryHasEVMFamily(t *testing.T) {
	t.Parallel()

	require.Contains(t, canceloperation.Registry.RegisteredFamilies(), chainselectors.FamilyEVM)

	seq, err := canceloperation.Registry.SequenceForFamily(chainselectors.FamilyEVM)
	require.NoError(t, err)
	require.NotNil(t, seq)
}
