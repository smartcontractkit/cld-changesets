package canceloperation

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/changeset/sequenceutils"
	cldfdatastore "github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldfproposalutils "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

// OperationID identifies a scheduled Timelock operation. It is the 32-byte id
// the Timelock contract assigns to a batch (for EVM, the hashOperationBatch result).
type OperationID [32]byte

func (id OperationID) Hex() string {
	return "0x" + hex.EncodeToString(id[:])
}

// ParseOperationID decodes a hex-encoded 32-byte operation id. A 0x prefix is optional.
func ParseOperationID(raw string) (OperationID, error) {
	var id OperationID

	trimmed := strings.TrimPrefix(strings.TrimPrefix(raw, "0x"), "0X")
	if trimmed == "" {
		return id, errors.New("operation id must not be empty")
	}
	decoded, err := hex.DecodeString(trimmed)
	if err != nil {
		return id, fmt.Errorf("operation id %q is not valid hex: %w", raw, err)
	}
	if len(decoded) != len(id) {
		return id, fmt.Errorf("operation id %q must be %d bytes, got %d", raw, len(id), len(decoded))
	}
	copy(id[:], decoded)
	if id == (OperationID{}) {
		return id, errors.New("operation id must not be zero")
	}

	return id, nil
}

// ChainCancelOperationInput lists the Timelock operations to cancel on one chain.
type ChainCancelOperationInput struct {
	ChainSelector uint64 `json:"chainSelector"`
	// Qualifier selects, together with ChainSelector, the Timelock contract in the datastore
	// that holds the operations to cancel (the target of the cancel call).
	//
	// It is independent of the MCMS input's Qualifier, which selects the Timelock and MCMS
	// contracts that execute the proposal. The two may differ, which allows one Timelock to
	// cancel operations on another. An empty value does not fall back to the MCMS qualifier:
	// it matches any qualifier, so it resolves only if the chain has exactly one Timelock.
	Qualifier string `json:"qualifier"`
	// OperationIDs are hex-encoded 32-byte Timelock operation ids, with or without a 0x prefix.
	OperationIDs []string `json:"operationIds"`
}

// Input is the cancel-operation changeset configuration.
type Input struct {
	sequenceutils.WithMCMS[[]ChainCancelOperationInput]
	GasBoostConfig *cldfproposalutils.GasBoostConfig `json:"gasBoostConfig,omitempty"`
}

// SeqInput is the family-agnostic, per-chain request for a cancel-operation sequence.
type SeqInput struct {
	ChainSelector uint64 `json:"chainSelector"`
	// Qualifier selects the target Timelock whose operations are cancelled. It is independent
	// of MCMS.Qualifier, which selects the Timelock and MCMS that execute the proposal.
	Qualifier      string                            `json:"qualifier"`
	OperationIDs   []OperationID                     `json:"operationIds"`
	MCMS           *cldf.MCMSTimelockProposalInput   `json:"mcms"`
	GasBoostConfig *cldfproposalutils.GasBoostConfig `json:"gasBoostConfig,omitempty"`
}

// Deps is the read-only dependency bundle available to every family sequence.
type Deps struct {
	BlockChains chain.BlockChains
	DataStore   cldfdatastore.DataStore
}

// Sequence is the required operations sequence type for all family implementations.
//
// A sequence must return one batch operation per operation id, in input order,
// so that each cancellation can be executed independently.
type Sequence = operations.Sequence[SeqInput, sequenceutils.OnChainOutput, Deps]

// EnvFromDeps reconstructs the environment fields sequences need for datastore resolution.
func EnvFromDeps(deps Deps) cldf.Environment {
	return cldf.Environment{
		BlockChains: deps.BlockChains,
		DataStore:   deps.DataStore,
	}
}
