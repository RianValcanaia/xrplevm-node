package fabricevents

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
)

// Pagador executa o pagamento no ERC20. A implementação de produção chama pagar(pagador, recebedor, valor)
// por EVM; os testes usam uma dupla.
type Pagador interface {
	// Pagar devolve (true, nil) se o ERC20 pagou, (false, nil) se recusou (ex.: sem saldo) e erro se a
	// chamada falhou (revert, token inexistente, operador errado...). Só pode alterar estado em ctx.
	Pagar(ctx sdk.Context, token common.Address, p Pagamento, gasLimit uint64) (bool, error)
}

// OperadorEVM é o endereço EVM com o qual o módulo chama o ERC20: o da conta do módulo. É esse endereço que o
// PagamentoERC20 deve ter como operador (definirOperador).
func OperadorEVM() common.Address {
	return common.BytesToAddress(authtypes.NewModuleAddress(ModuleName))
}

const pagarABIJSON = `[{"type":"function","name":"pagar","stateMutability":"nonpayable",
"inputs":[{"name":"pagador","type":"address"},{"name":"recebedor","type":"address"},{"name":"valor","type":"uint256"}],
"outputs":[{"name":"","type":"bool"}]}]`

var pagarABI = mustABI(pagarABIJSON)

func mustABI(s string) abi.ABI {
	a, err := abi.JSON(strings.NewReader(s))
	if err != nil {
		panic(err)
	}
	return a
}

type evmPagador interface {
	statedb.Keeper
	ApplyMessage(ctx sdk.Context, stateDB *statedb.StateDB, msg core.Message, tracer *tracing.Hooks, commit, callFromPrecompile, internal bool) (*evmtypes.MsgEthereumTxResponse, error)
}

type sequencias interface {
	GetSequence(ctx context.Context, addr sdk.AccAddress) (uint64, error)
}

// EVMPagador chama o ERC20 pelo keeper da EVM, a partir da conta do módulo, sem tx assinada, sem taxa e com o
// limite de gás da configuração. Não usa CallEVM porque ele zera e consome todo o medidor de gás quando a
// chamada falha; aqui o gás de uma chamada que falha é só o que ela gastou.
type EVMPagador struct {
	evm      evmPagador
	accounts sequencias
}

func NewEVMPagador(evm evmPagador, accounts sequencias) (*EVMPagador, error) {
	if evm == nil || accounts == nil {
		return nil, fmt.Errorf("EVMPagador precisa do keeper da EVM e do keeper de contas")
	}
	return &EVMPagador{evm: evm, accounts: accounts}, nil
}

func (e *EVMPagador) Pagar(ctx sdk.Context, token common.Address, p Pagamento, gasLimit uint64) (bool, error) {
	data, err := pagarABI.Pack("pagar", p.Pagador, p.Recebedor, p.Valor)
	if err != nil {
		return false, err
	}
	from := OperadorEVM()
	nonce, err := e.accounts.GetSequence(ctx, from.Bytes())
	if err != nil {
		return false, fmt.Errorf("conta do módulo: %w", err)
	}
	msg := core.Message{
		From: from, To: &token, Nonce: nonce, Value: new(big.Int), GasLimit: gasLimit,
		GasPrice: new(big.Int), GasTipCap: new(big.Int), GasFeeCap: new(big.Int),
		Data: data, AccessList: ethtypes.AccessList{},
	}
	stateDB := statedb.New(ctx, e.evm, statedb.NewEmptyTxConfig())
	res, err := e.evm.ApplyMessage(ctx, stateDB, msg, nil, true, false, true)
	if err != nil {
		return false, err
	}
	ctx.GasMeter().ConsumeGas(res.GasUsed, "pagar")
	if res.Failed() {
		return false, fmt.Errorf("pagar falhou: %s", res.VmError)
	}
	out, err := pagarABI.Unpack("pagar", res.Ret)
	if err != nil || len(out) != 1 {
		return false, fmt.Errorf("retorno de pagar inválido")
	}
	pago, ok := out[0].(bool)
	if !ok {
		return false, fmt.Errorf("retorno de pagar inválido")
	}
	return pago, nil
}
