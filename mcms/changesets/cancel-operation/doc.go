// Package canceloperation provides a multi-family changeset that cancels scheduled
// Timelock operations through an MCMS cancel proposal.
//
// The input lists, per chain selector, the hex-encoded 32-byte Timelock operation ids to
// cancel. MCMS input is required and its TimelockAction must be "cancel". Each chain
// selector may appear only once.
//
// For every operation id the changeset emits one batch operation that calls cancel on
// the chain's Timelock contract. Batch operations are not merged, so each cancellation
// can be executed independently. The on-chain state of the operations is not checked.
//
// # Timelock qualifiers
//
// Two Timelock contracts can be involved on a chain, each selected by its own qualifier:
//
//   - the target Timelock, which holds the operations and receives the cancel call. It is
//     resolved from the datastore by the entry's chain selector and its Qualifier.
//   - the executing Timelock (and MCMS), which runs the proposal. It is resolved by the
//     chain selector and the Qualifier of the MCMS input, and is only used when MCMS is set.
//
// The qualifiers are independent and may differ, so one Timelock can cancel operations on
// another. In that case the executing Timelock needs the admin or canceller role on the
// target Timelock. When they are the same, the Timelock cancels on itself.
//
// An empty entry Qualifier does not default to the MCMS qualifier: it matches any qualifier
// and resolves only when the chain has exactly one Timelock in the datastore.
//
// # Chain families
//
// Each family registers a sequence (and optionally a verify hook) in [Registry] from its
// own package, usually in init. The sequence returns one batch operation per operation id.
// Blank-import the families you need, or import the all subpackage:
//
//	_ "github.com/smartcontractkit/cld-changesets/mcms/evm/readers"
//	_ "github.com/smartcontractkit/cld-changesets/mcms/evm/cancel-operation"
//
// # Prerequisites
//
// Cancelling requires the cancel call to be authorised on the Timelock contract of each chain.
// See the family packages for family-specific requirements.
package canceloperation
