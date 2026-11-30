package stellardeploy

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	protocolrpc "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
	"github.com/stretchr/testify/require"

	chainselectors "github.com/smartcontractkit/chain-selectors"
	cldfstellar "github.com/smartcontractkit/chainlink-deployments-framework/chain/stellar"
	"github.com/smartcontractkit/chainlink-deployments-framework/changeset/sequenceutils"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	mcmscontracts "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/contracts/mcms"
	cldfproposalutils "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils"
	cldftesthelpers "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils/testhelpers"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	"github.com/smartcontractkit/chainlink-deployments-framework/pkg/logger"
	mcmsstellar "github.com/smartcontractkit/mcms/sdk/stellar"
	mcmstypes "github.com/smartcontractkit/mcms/types"

	stellardeployment "github.com/smartcontractkit/chainlink-stellar/deployment"

	"github.com/smartcontractkit/cld-changesets/mcms/changesets/deploy"
	stellartestutils "github.com/smartcontractkit/cld-changesets/mcms/stellar/internal"
)

var stellarMCMSTypes = []cldf.ContractType{
	mcmscontracts.ProposerManyChainMultisig,
	mcmscontracts.CancellerManyChainMultisig,
	mcmscontracts.BypasserManyChainMultisig,
	mcmscontracts.RBACTimelock,
}

//nolint:paralleltest // subtests share one localnet deployment and must run in order
func TestSeqDeployMCMSWithTimelock_Reconcile(t *testing.T) {
	selector := chainselectors.STELLAR_LOCALNET.Selector
	rt := stellartestutils.NewStellarRuntime(t, selector)

	chain, ok := rt.Environment().BlockChains.StellarChains()[selector]
	require.True(t, ok)

	deployer, err := stellardeployment.NewDeployerFromChain(chain)
	require.NoError(t, err)

	inspector := mcmsstellar.NewInspectorFromInvoker(deployer)

	qualifier := "reconcile"
	cfg := cldftesthelpers.SingleGroupTimelockConfig(t)
	cfg.Qualifier = &qualifier
	cfg.TimelockMinDelay = big.NewInt(5)

	stellartestutils.DeployMCMSWithTimelock(t, rt, selector, cfg)

	refs := make(map[cldf.ContractType]string, len(stellarMCMSTypes))
	for _, contractType := range stellarMCMSTypes {
		refs[contractType] = stellartestutils.ResolveContract(t, rt.Environment(), selector, contractType, qualifier)
	}
	proposer := refs[mcmscontracts.ProposerManyChainMultisig]

	laterConfig, err := mcmstypes.NewConfig(
		1,
		[]common.Address{common.HexToAddress("0x0000000000000000000000000000000000000009")},
		nil,
	)
	require.NoError(t, err)

	t.Run("ref-backed rerun keeps later config and sends no transaction", func(t *testing.T) {
		_, err := mcmsstellar.NewConfigurer(deployer).SetConfig(t.Context(), proposer, &laterConfig, true)
		require.NoError(t, err)

		before := accountSequence(t, chain, deployer.SignerAddress())
		stellartestutils.DeployMCMSWithTimelock(t, rt, selector, cfg)
		require.Equal(t, before, accountSequence(t, chain, deployer.SignerAddress()))

		got, err := inspector.GetConfig(t.Context(), proposer)
		require.NoError(t, err)
		require.True(t, laterConfig.Equals(got))
	})

	t.Run("adoption without reports or refs repairs drift and reads back", func(t *testing.T) {
		before := accountSequence(t, chain, deployer.SignerAddress())

		out, err := runSequence(t, rt.Environment(), datastore.NewMemoryDataStore().Seal(), cfg)
		require.NoError(t, err)

		adopted := make(map[cldf.ContractType]string, len(out.Metadata.Addresses))
		for _, ref := range out.Metadata.Addresses {
			adopted[cldf.ContractType(ref.Type)] = ref.Address
		}
		require.Equal(t, refs, adopted)

		// Only the proposer set_config repair sends a transaction.
		require.Equal(t, before+1, accountSequence(t, chain, deployer.SignerAddress()))

		got, err := inspector.GetConfig(t.Context(), proposer)
		require.NoError(t, err)
		require.True(t, cfg.Proposer.Equals(got))
	})

	for _, missing := range stellarMCMSTypes {
		t.Run("missing referenced "+string(missing)+" fails", func(t *testing.T) {
			ds := datastore.NewMemoryDataStore()
			gone := neverCreatedContractID(t, chain, deployer.SignerAddress())
			for contractType, address := range refs {
				if contractType == missing {
					address = gone
				}
				require.NoError(t, ds.Addresses().Add(newAddressRef(selector, contractType, address, qualifier, "")))
			}

			before := accountSequence(t, chain, deployer.SignerAddress())

			_, err := runSequence(t, rt.Environment(), ds.Seal(), cfg)

			require.ErrorContains(t, err, gone+" has no contract instance")
			require.Equal(t, before, accountSequence(t, chain, deployer.SignerAddress()))
		})
	}
}

// runSequence executes the sequence with an empty report history.
func runSequence(
	t *testing.T,
	env cldf.Environment,
	ds datastore.DataStore,
	cfg cldfproposalutils.MCMSWithTimelockConfig,
) (sequenceutils.OnChainOutput, error) {
	t.Helper()

	bundle := operations.NewBundle(t.Context, logger.Test(t), operations.NewMemoryReporter())
	report, err := operations.ExecuteSequence(
		bundle,
		seqDeployMCMSWithTimelock,
		deploy.Deps{BlockChains: env.BlockChains, DataStore: ds},
		deploy.ChainInput{ChainSelector: chainselectors.STELLAR_LOCALNET.Selector, Config: cfg},
	)

	return report.Output, err
}

func neverCreatedContractID(t *testing.T, chain cldfstellar.Chain, deployerAddress string) string {
	t.Helper()

	contractID, err := computeContractID(
		chain.NetworkPassphrase,
		deployerAddress,
		deriveDeploymentSalt(mcmscontracts.RBACTimelock, "never-created"),
	)
	require.NoError(t, err)

	return contractID
}

// accountSequence reads the account's sequence number, which every submitted
// transaction increments and simulation does not.
func accountSequence(t *testing.T, chain cldfstellar.Chain, address string) int64 {
	t.Helper()

	accountID, err := xdr.AddressToAccountId(address)
	require.NoError(t, err)

	key, err := xdr.LedgerKey{
		Type:    xdr.LedgerEntryTypeAccount,
		Account: &xdr.LedgerKeyAccount{AccountId: accountID},
	}.MarshalBinaryBase64()
	require.NoError(t, err)

	response, err := chain.Client.GetLedgerEntries(t.Context(), protocolrpc.GetLedgerEntriesRequest{Keys: []string{key}})
	require.NoError(t, err)
	require.Len(t, response.Entries, 1)

	var entry xdr.LedgerEntryData
	require.NoError(t, xdr.SafeUnmarshalBase64(response.Entries[0].DataXDR, &entry))

	return int64(entry.MustAccount().SeqNum)
}
