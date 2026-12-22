package evmcanceloperation

import (
	chainselectors "github.com/smartcontractkit/chain-selectors"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
)

func init() {
	canceloperation.Registry.Register(Registration())
}

func Registration() canceloperation.Registration {
	return canceloperation.Registration{
		Family:   chainselectors.FamilyEVM,
		Sequence: seqCancelOperation,
		Verify:   validateEVMChains,
	}
}
