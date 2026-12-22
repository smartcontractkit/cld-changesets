package evmcanceloperation

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/samber/lo"
	cldfevm "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldfproposalutils "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils"
	cldftesthelpers "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils/testhelpers"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/onchain"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/runtime"
	"github.com/smartcontractkit/chainlink-deployments-framework/pkg/logger"
	mcmsbindings "github.com/smartcontractkit/mcms/sdk/evm/bindings"
	"github.com/stretchr/testify/require"

	canceloperation "github.com/smartcontractkit/cld-changesets/mcms/changesets/cancel-operation"
	deploy "github.com/smartcontractkit/cld-changesets/mcms/changesets/deploy"
	evmreaders "github.com/smartcontractkit/cld-changesets/mcms/evm/readers"

	_ "github.com/smartcontractkit/cld-changesets/mcms/evm/deploy"
)

var privateKey = "99eda0c3119838e71100f30fef285c0f2e42233d4e48029c6e56dd90fed4775e" // 0xe6e19B228fB82919849f5E38F986673a86C56D7a

// newEVMRuntime starts a simulated EVM chain with an MCMS + Timelock deployment. The deployer key
// is the Timelock admin, so it can both schedule and cancel operations directly.
func newEVMRuntime(t *testing.T, selector uint64) *runtime.Runtime {
	t.Helper()

	rt, err := runtime.New(t.Context(), runtime.WithEnvOpts(
		environment.WithEVMSimulatedWithConfig(t, []uint64{selector}, onchain.EVMSimLoaderConfig{
			AdminAccount: lo.Must(crypto.HexToECDSA(privateKey)),
		}),
		environment.WithLogger(logger.Test(t)),
	))
	require.NoError(t, err)

	err = rt.Exec(runtime.ChangesetTask(deploy.Changeset{}, deploy.Input{
		ConfigByChain: map[uint64]cldfproposalutils.MCMSWithTimelockConfig{
			selector: cldftesthelpers.SingleGroupTimelockConfig(t),
		},
	}))
	require.NoError(t, err)

	return rt
}

func timelockFromEnv(t *testing.T, env cldf.Environment, selector uint64) common.Address {
	t.Helper()

	ref, err := evmreaders.Reader{}.GetTimelockRef(env, selector, cldf.MCMSTimelockProposalInput{})
	require.NoError(t, err)

	return common.HexToAddress(ref.Address)
}

// scheduleOperation schedules a no-op batch on the Timelock using the deployer key (a Timelock admin)
// and returns its operation id. A different salt yields a different id.
func scheduleOperation(
	t *testing.T, chain cldfevm.Chain, timelock common.Address, salt byte,
) canceloperation.OperationID {
	t.Helper()

	tl, err := mcmsbindings.NewRBACTimelock(timelock, chain.Client)
	require.NoError(t, err)

	calls := []mcmsbindings.RBACTimelockCall{{Target: timelock, Value: big.NewInt(0), Data: []byte{}}}
	saltBytes := [32]byte{31: salt}
	id, err := tl.HashOperationBatch(&bind.CallOpts{}, calls, [32]byte{}, saltBytes)
	require.NoError(t, err)
	minDelay, err := tl.GetMinDelay(&bind.CallOpts{})
	require.NoError(t, err)

	tx, err := tl.ScheduleBatch(chain.DeployerKey, calls, [32]byte{}, saltBytes, minDelay)
	require.NoError(t, err)
	_, err = chain.Confirm(tx)
	require.NoError(t, err)
	require.True(t, isPending(t, chain, timelock, id), "operation must be pending after scheduling")

	return id
}

func isPending(t *testing.T, chain cldfevm.Chain, timelock common.Address, id canceloperation.OperationID) bool {
	t.Helper()

	tl, err := mcmsbindings.NewRBACTimelock(timelock, chain.Client)
	require.NoError(t, err)
	pending, err := tl.IsOperationPending(&bind.CallOpts{}, id)
	require.NoError(t, err)

	return pending
}
