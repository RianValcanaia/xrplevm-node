//go:build test

package fabricevents_test

import (
	"math/big"
	"os"
	"strings"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/xrplevm/node/v10/app"
	exrpcommon "github.com/xrplevm/node/v10/testutil/integration/exrp/common"
	exrpintegration "github.com/xrplevm/node/v10/testutil/integration/exrp/integration"
	"github.com/xrplevm/node/v10/x/fabricevents"
)

// Esses testes rodam o PagamentoERC20 de verdade (o bytecode de testdata/, o mesmo que o repositório IC_AINA27
// implanta na Besu) dentro do app da XRPL EVM, e chamam pagar pelo EVMPagador, que é o que o módulo usa.

const erc20ABI = `[
{"type":"function","name":"mint","inputs":[{"name":"para","type":"address"},{"name":"valor","type":"uint256"}],"outputs":[]},
{"type":"function","name":"definirOperador","inputs":[{"name":"operador_","type":"address"}],"outputs":[]},
{"type":"function","name":"balanceOf","inputs":[{"name":"a","type":"address"}],"outputs":[{"name":"","type":"uint256"}]}
]`

type ambiente struct {
	t        *testing.T
	n        *exrpintegration.UnitTestIntegrationNetwork
	ctx      sdk.Context
	abi      abi.ABI
	deployer common.Address
	token    common.Address
}

func novoAmbiente(t *testing.T) *ambiente {
	t.Helper()
	evmGen := evmtypes.DefaultGenesisState()
	evmGen.Params.EvmDenom = app.BaseDenom
	n := exrpintegration.NewUnitTestNetwork(
		exrpcommon.WithBondDenom("apoa"),
		exrpcommon.WithMaxValidators(7),
		exrpcommon.WithMinDepositAmt(sdkmath.NewInt(1)),
		exrpcommon.WithCustomGenesis(exrpcommon.CustomGenesisState{evmtypes.ModuleName: evmGen}),
	)
	a, err := abi.JSON(strings.NewReader(erc20ABI))
	require.NoError(t, err)
	e := &ambiente{t: t, n: n, ctx: n.GetContext(), abi: a, deployer: common.HexToAddress("0xd0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0")}
	acc := n.App.AccountKeeper.NewAccountWithAddress(e.ctx, e.deployer.Bytes())
	n.App.AccountKeeper.SetAccount(e.ctx, acc)
	n.App.AccountKeeper.GetModuleAccount(e.ctx, fabricevents.ModuleName)

	bin, err := os.ReadFile("testdata/PagamentoERC20.bin")
	require.NoError(t, err)
	code := common.FromHex(strings.TrimSpace(string(bin)))
	supply := common.LeftPadBytes(big.NewInt(1_000_000).Bytes(), 32)
	e.token = crypto.CreateAddress(e.deployer, 0)
	res, err := n.App.EvmKeeper.CallEVMWithData(e.ctx, e.stateDB(), e.deployer, nil, append(code, supply...), true, false, nil)
	require.NoError(t, err)
	require.False(t, res.Failed(), res.VmError)
	require.Equal(t, int64(1_000_000), e.saldo(e.deployer), "o ERC20 não foi implantado como esperado")
	// o código implantado tem o hash do `make hash-erc20` do IC_AINA27 (o mesmo da Besu)
	conta := n.App.EvmKeeper.GetAccount(e.ctx, e.token)
	require.NotNil(t, conta)
	implantado := n.App.EvmKeeper.GetCode(e.ctx, common.BytesToHash(conta.CodeHash))
	require.Equal(t, "0x6b76e29d89f726fa4d343b6746abad7e81bdc577c953f780a4e7af6ba45c2ebd", crypto.Keccak256Hash(implantado).Hex())
	return e
}

func (e *ambiente) stateDB() *statedb.StateDB {
	return statedb.New(e.ctx, e.n.App.EvmKeeper, statedb.NewEmptyTxConfig())
}

// chama executa um método do ERC20 como `de`, na própria EVM, e devolve o resultado ou o erro.
func (e *ambiente) chama(de common.Address, metodo string, args ...interface{}) ([]byte, error) {
	data, err := e.abi.Pack(metodo, args...)
	require.NoError(e.t, err)
	res, err := e.n.App.EvmKeeper.CallEVMWithData(e.ctx, e.stateDB(), de, &e.token, data, true, false, nil)
	if err != nil {
		return nil, err
	}
	return res.Ret, nil
}

func (e *ambiente) saldo(a common.Address) int64 {
	ret, err := e.chama(e.deployer, "balanceOf", a)
	require.NoError(e.t, err)
	return new(big.Int).SetBytes(ret).Int64()
}

func (e *ambiente) pagador() *fabricevents.EVMPagador {
	p, err := fabricevents.NewEVMPagador(e.n.App.EvmKeeper, e.n.App.AccountKeeper)
	require.NoError(e.t, err)
	return p
}

func endereco(b byte) common.Address { return common.BytesToAddress(bytesIguais(b, 20)) }
func bytesIguais(b byte, n int) []byte {
	bz := make([]byte, n)
	for i := range bz {
		bz[i] = b
	}
	return bz
}

func pag(pagador, recebedor common.Address, valor int64) fabricevents.Pagamento {
	return fabricevents.Pagamento{ID: [32]byte{0xaa}, Pagador: pagador, Recebedor: recebedor, Valor: big.NewInt(valor)}
}

func TestEVMPagadorComERC20Real(t *testing.T) {
	e := novoAmbiente(t)
	alice, bob := endereco(0x11), endereco(0x22)
	_, err := e.chama(e.deployer, "mint", alice, big.NewInt(100))
	require.NoError(t, err)

	// operador ainda não definido: pagar reverte (ApenasOperador) e o EVMPagador devolve erro
	ok, err := e.pagador().Pagar(e.ctx, e.token, pag(alice, bob, 30), 1_000_000)
	require.Error(t, err)
	require.False(t, ok)
	require.Equal(t, int64(100), e.saldo(alice))

	// a conta do módulo vira o operador
	_, err = e.chama(e.deployer, "definirOperador", fabricevents.OperadorEVM())
	require.NoError(t, err)

	// pagamento com saldo: true, e o saldo anda
	antes := e.ctx.GasMeter().GasConsumed()
	ok, err = e.pagador().Pagar(e.ctx, e.token, pag(alice, bob, 30), 1_000_000)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, int64(70), e.saldo(alice))
	require.Equal(t, int64(30), e.saldo(bob))
	require.Greater(t, e.ctx.GasMeter().GasConsumed(), antes, "o gás do pagar tem de ser cobrado")

	// sem saldo: false, sem erro (o ERC20 não reverte) e nada muda
	ok, err = e.pagador().Pagar(e.ctx, e.token, pag(alice, bob, 71), 1_000_000)
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, int64(70), e.saldo(alice))
	require.Equal(t, int64(30), e.saldo(bob))

	// recebedor zero: false
	ok, err = e.pagador().Pagar(e.ctx, e.token, pag(alice, common.Address{}, 1), 1_000_000)
	require.NoError(t, err)
	require.False(t, ok)

	// valor exato do saldo: paga tudo
	ok, err = e.pagador().Pagar(e.ctx, e.token, pag(alice, bob, 70), 1_000_000)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, int64(0), e.saldo(alice))
	require.Equal(t, int64(100), e.saldo(bob))

	// endereço que não é contrato: erro (retorno vazio), não "false"
	ok, err = e.pagador().Pagar(e.ctx, endereco(0x99), pag(alice, bob, 1), 1_000_000)
	require.Error(t, err)
	require.False(t, ok)

	// gás insuficiente: erro, não pagamento
	_, err = e.chama(e.deployer, "mint", alice, big.NewInt(10))
	require.NoError(t, err)
	ok, err = e.pagador().Pagar(e.ctx, e.token, pag(alice, bob, 5), 21_500)
	require.Error(t, err)
	require.False(t, ok)
	require.Equal(t, int64(10), e.saldo(alice))
}

// O caminho completo do módulo: pacote de 128 bytes -> OnRecvPacket -> EVMPagador -> ERC20 -> ack de 64 bytes.
func TestOnRecvPacketComERC20Real(t *testing.T) {
	e := novoAmbiente(t)
	alice, bob := endereco(0x11), endereco(0x22)
	_, err := e.chama(e.deployer, "mint", alice, big.NewInt(100))
	require.NoError(t, err)
	_, err = e.chama(e.deployer, "definirOperador", fabricevents.OperadorEVM())
	require.NoError(t, err)

	k := fabricevents.NewKeeper(e.n.App.GetKey(fabricevents.ModuleName), nil).
		WithPagador(e.pagador()).
		ComRota(func(sdk.Context, channeltypes.Packet, fabricevents.Config) error { return nil })
	k.SetConfig(e.ctx, fabricevents.Config{AllowedClientIDs: []string{"fabric-msp-0"}, GasLimit: 1_000_000})
	k.SetToken(e.ctx, e.token)
	m := fabricevents.IBCModule{Keeper: k}

	receber := func(p fabricevents.Pagamento) fabricevents.AckPagamento {
		ack := m.OnRecvPacket(e.ctx, fabricevents.Version, channeltypes.Packet{Data: fabricevents.CodificarPacote(p)}, nil)
		require.Len(t, ack.Acknowledgement(), fabricevents.TamanhoAck)
		return ack.(fabricevents.AckPagamento)
	}

	a := receber(pag(alice, bob, 30))
	require.Equal(t, fabricevents.CodigoOK, a.Codigo)
	require.Equal(t, [32]byte{0xaa}, a.ID)
	require.Equal(t, int64(70), e.saldo(alice))
	require.Equal(t, int64(30), e.saldo(bob))

	// sem saldo: RECUSADO, nada muda
	a = receber(pag(alice, bob, 71))
	require.Equal(t, fabricevents.CodigoRecusado, a.Codigo)
	require.Equal(t, int64(70), e.saldo(alice))
	require.Equal(t, int64(30), e.saldo(bob))

	// token errado (não é contrato): FALHA, nada muda
	k.SetToken(e.ctx, endereco(0x99))
	a = receber(pag(alice, bob, 1))
	require.Equal(t, fabricevents.CodigoFalha, a.Codigo)
	require.Equal(t, int64(70), e.saldo(alice))
}
