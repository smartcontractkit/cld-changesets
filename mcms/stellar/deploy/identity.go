package stellardeploy

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/stellar/go-stellar-sdk/network"
	protocolrpc "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"

	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	"github.com/smartcontractkit/cld-changesets/internal/semvers"
)

const deploymentSaltDomain = "chainlink:stellar:mcms"

// initializedKey is the instance storage key the MCMS and Timelock
// constructors set through Initializable::init.
const initializedKey = xdr.ScSymbol("INIT")

type ledgerEntryReader interface {
	GetLedgerEntries(ctx context.Context, request protocolrpc.GetLedgerEntriesRequest) (protocolrpc.GetLedgerEntriesResponse, error)
}

type deploymentIdentity struct {
	Salt       [32]byte
	ContractID string
	Existing   bool
}

type contractInstanceIdentity struct {
	Exists      bool
	IsWASM      bool
	WASMHash    xdr.Hash
	Initialized bool
}

func deriveDeploymentSalt(contractType cldf.ContractType, qualifier string) [32]byte {
	input := fmt.Sprintf(
		"%s:%s:%s:%s",
		deploymentSaltDomain,
		contractType,
		qualifier,
		semvers.V1_0_0.String(),
	)

	return sha256.Sum256([]byte(input))
}

func computeContractID(networkPassphrase string, deployerAddress string, salt [32]byte) (string, error) {
	if networkPassphrase == "" {
		return "", errors.New("compute Stellar contract ID: network passphrase is empty")
	}
	if deployerAddress == "" {
		return "", errors.New("compute Stellar contract ID: deployer address is empty")
	}

	accountID, err := xdr.AddressToAccountId(deployerAddress)
	if err != nil {
		return "", fmt.Errorf("compute Stellar contract ID: decode deployer address %q: %w", deployerAddress, err)
	}

	networkID := network.ID(networkPassphrase)
	preimage := xdr.HashIdPreimage{
		Type: xdr.EnvelopeTypeEnvelopeTypeContractId,
		ContractId: &xdr.HashIdPreimageContractId{
			NetworkId: xdr.Hash(networkID),
			ContractIdPreimage: xdr.ContractIdPreimage{
				Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAddress,
				FromAddress: &xdr.ContractIdPreimageFromAddress{
					Address: xdr.ScAddress{
						Type:      xdr.ScAddressTypeScAddressTypeAccount,
						AccountId: &accountID,
					},
					Salt: xdr.Uint256(salt),
				},
			},
		},
	}

	encodedPreimage, err := preimage.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("compute Stellar contract ID: marshal contract ID preimage: %w", err)
	}

	contractHash := sha256.Sum256(encodedPreimage)
	contractID, err := strkey.Encode(strkey.VersionByteContract, contractHash[:])
	if err != nil {
		return "", fmt.Errorf("compute Stellar contract ID: encode contract strkey: %w", err)
	}

	return contractID, nil
}

func resolveDeploymentIdentity(
	ctx context.Context,
	reader ledgerEntryReader,
	networkPassphrase string,
	deployerAddress string,
	contractType cldf.ContractType,
	qualifier string,
	wasm []byte,
) (deploymentIdentity, error) {
	if reader == nil {
		return deploymentIdentity{}, errors.New("resolve Stellar deployment identity: ledger reader is nil")
	}
	if networkPassphrase == "" {
		return deploymentIdentity{}, errors.New("resolve Stellar deployment identity: network passphrase is empty")
	}
	if deployerAddress == "" {
		return deploymentIdentity{}, errors.New("resolve Stellar deployment identity: deployer address is empty")
	}
	if contractType == "" {
		return deploymentIdentity{}, errors.New("resolve Stellar deployment identity: contract type is empty")
	}
	if len(wasm) == 0 {
		return deploymentIdentity{}, errors.New("resolve Stellar deployment identity: WASM is empty")
	}

	salt := deriveDeploymentSalt(contractType, qualifier)
	contractID, err := computeContractID(networkPassphrase, deployerAddress, salt)
	if err != nil {
		return deploymentIdentity{}, fmt.Errorf("resolve Stellar deployment identity for %s: %w", contractType, err)
	}

	instance, err := readContractInstanceIdentity(ctx, reader, contractID)
	if err != nil {
		return deploymentIdentity{}, fmt.Errorf(
			"resolve Stellar deployment identity for %s at %s: %w",
			contractType,
			contractID,
			err,
		)
	}

	identity := deploymentIdentity{Salt: salt, ContractID: contractID, Existing: instance.Exists}
	if !instance.Exists {
		return identity, nil
	}

	// Another salt would silently fork the qualifier's address, so a conflict
	// is resolved with another deployer instead.
	if !instance.IsWASM || instance.WASMHash != xdr.Hash(sha256.Sum256(wasm)) {
		return deploymentIdentity{}, fmt.Errorf(
			"resolve Stellar deployment identity for %s with qualifier %q: %s runs different WASM; deploy with another deployer",
			contractType,
			qualifier,
			contractID,
		)
	}
	if !instance.Initialized {
		return deploymentIdentity{}, fmt.Errorf(
			"resolve Stellar deployment identity for %s with qualifier %q: %s is not initialized; deploy with another deployer",
			contractType,
			qualifier,
			contractID,
		)
	}

	return identity, nil
}

func readContractInstanceIdentity(
	ctx context.Context,
	reader ledgerEntryReader,
	contractID string,
) (contractInstanceIdentity, error) {
	contractAddress, err := contractScAddress(contractID)
	if err != nil {
		return contractInstanceIdentity{}, err
	}

	ledgerKey := xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract: contractAddress,
			Key: xdr.ScVal{
				Type: xdr.ScValTypeScvLedgerKeyContractInstance,
			},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	}

	keyXDR, err := ledgerKey.MarshalBinaryBase64()
	if err != nil {
		return contractInstanceIdentity{}, fmt.Errorf(
			"marshal Stellar contract instance ledger key for %s: %w",
			contractID,
			err,
		)
	}

	response, err := reader.GetLedgerEntries(
		ctx,
		protocolrpc.GetLedgerEntriesRequest{Keys: []string{keyXDR}},
	)
	if err != nil {
		return contractInstanceIdentity{}, fmt.Errorf(
			"get Stellar contract instance ledger entry for %s: %w",
			contractID,
			err,
		)
	}

	if len(response.Entries) == 0 {
		return contractInstanceIdentity{}, nil
	}
	if len(response.Entries) != 1 {
		return contractInstanceIdentity{}, fmt.Errorf(
			"get Stellar contract instance ledger entry for %s: expected 1 entry, got %d",
			contractID,
			len(response.Entries),
		)
	}

	entryResult := response.Entries[0]
	if entryResult.DataXDR == "" {
		return contractInstanceIdentity{}, fmt.Errorf(
			"get Stellar contract instance ledger entry for %s: response has empty data XDR",
			contractID,
		)
	}

	var entry xdr.LedgerEntryData
	if unmarshalErr := xdr.SafeUnmarshalBase64(entryResult.DataXDR, &entry); unmarshalErr != nil {
		return contractInstanceIdentity{}, fmt.Errorf(
			"decode Stellar contract instance ledger entry for %s: %w",
			contractID,
			unmarshalErr,
		)
	}

	contractData, ok := entry.GetContractData()
	if !ok {
		return contractInstanceIdentity{}, fmt.Errorf("ledger entry for Stellar contract %s is not contract data", contractID)
	}

	returnedContractID, err := contractIDFromScAddress(contractData.Contract)
	if err != nil {
		return contractInstanceIdentity{}, fmt.Errorf("decode returned Stellar contract address for %s: %w", contractID, err)
	}
	if returnedContractID != contractID {
		return contractInstanceIdentity{}, fmt.Errorf("stellar contract instance query for %s returned data for %s", contractID, returnedContractID)
	}

	instance, ok := contractData.Val.GetInstance()
	if !ok {
		return contractInstanceIdentity{}, fmt.Errorf("contract data for Stellar contract %s is not a contract instance", contractID)
	}

	wasmHash, ok := instance.Executable.GetWasmHash()
	if !ok {
		return contractInstanceIdentity{
			Exists: true,
		}, nil
	}

	return contractInstanceIdentity{
		Exists:      true,
		IsWASM:      true,
		WASMHash:    wasmHash,
		Initialized: hasSymbolKey(instance.Storage, initializedKey),
	}, nil
}

func hasSymbolKey(storage *xdr.ScMap, key xdr.ScSymbol) bool {
	if storage == nil {
		return false
	}

	for _, entry := range *storage {
		if symbol, ok := entry.Key.GetSym(); ok && symbol == key {
			return true
		}
	}

	return false
}

func contractScAddress(contractID string) (xdr.ScAddress, error) {
	rawContractID, err := strkey.Decode(strkey.VersionByteContract, contractID)
	if err != nil {
		return xdr.ScAddress{}, fmt.Errorf("decode Stellar contract ID %q: %w", contractID, err)
	}
	if len(rawContractID) != 32 {
		return xdr.ScAddress{}, fmt.Errorf("decode Stellar contract ID %q: expected 32 bytes, got %d", contractID, len(rawContractID))
	}

	var id xdr.ContractId
	copy(id[:], rawContractID)

	return xdr.ScAddress{
		Type:       xdr.ScAddressTypeScAddressTypeContract,
		ContractId: &id,
	}, nil
}

func contractIDFromScAddress(address xdr.ScAddress) (string, error) {
	if address.Type != xdr.ScAddressTypeScAddressTypeContract {
		return "", errors.New("stellar address is not a contract address")
	}

	contractID, ok := address.GetContractId()
	if !ok {
		return "", errors.New("stellar contract address has no contract ID")
	}

	encoded, err := strkey.Encode(strkey.VersionByteContract, contractID[:])
	if err != nil {
		return "", fmt.Errorf("encode Stellar contract ID: %w", err)
	}

	return encoded, nil
}
