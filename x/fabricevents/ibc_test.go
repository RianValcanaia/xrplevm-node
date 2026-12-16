package fabricevents

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	storetypes "cosmossdk.io/store/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	"github.com/ethereum/go-ethereum/common"
)

// pagadorFalso grava uma marca no estado (para ver se a mudança vale ou é descartada), gasta gás e devolve o
// que o teste pediu.
type pagadorFalso struct {
	key     storetypes.StoreKey
	pago    bool
	err     error
	gas     uint64
	chamado int
	token   common.Address
	pag     Pagamento
	limite  uint64
}

func (f *pagadorFalso) Pagar(ctx sdk.Context, token common.Address, p Pagamento, gasLimit uint64) (bool, error) {
	f.chamado++
	f.token, f.pag, f.limite = token, p, gasLimit
	ctx.KVStore(f.key).Set([]byte("marca"), []byte("pago"))
	ctx.GasMeter().ConsumeGas(f.gas, "pagar falso")
	return f.pago, f.err
}

var tokenTeste = common.HexToAddress("0x" + strings.Repeat("ab", 20))

type cenario struct {
	t      *testing.T
	ctx    sdk.Context
	key    *storetypes.KVStoreKey
	pagar  *pagadorFalso
	modulo IBCModule
	rota   error
}

func novoCenario(t *testing.T) *cenario {
	key := storetypes.NewKVStoreKey(ModuleName)
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("test")).
		WithGasMeter(storetypes.NewGasMeter(10_000_000))
	c := &cenario{t: t, ctx: ctx, key: key, pagar: &pagadorFalso{key: key, pago: true, gas: 50_000}}
	k := NewKeeper(key, nil).WithPagador(c.pagar)
	k.rota = func(sdk.Context, channeltypes.Packet, Config) error { return c.rota }
	k.SetConfig(ctx, Config{AllowedClientIDs: []string{"fabric-msp-0"}, GasLimit: 1_000_000})
	k.SetToken(ctx, tokenTeste)
	c.modulo = IBCModule{Keeper: k}
	return c
}

func (c *cenario) receber(dados []byte) AckPagamento {
	c.t.Helper()
	ack := c.modulo.OnRecvPacket(c.ctx, Version, channeltypes.Packet{Data: dados}, nil)
	a, ok := ack.(AckPagamento)
	if !ok {
		c.t.Fatalf("ack de outro tipo: %T", ack)
	}
	if len(ack.Acknowledgement()) != TamanhoAck {
		c.t.Fatalf("ack com %d bytes (o ibc-go exige não vazio e o Fabric lê 64)", len(ack.Acknowledgement()))
	}
	return a
}

func (c *cenario) estadoGravado() bool {
	return string(c.ctx.KVStore(c.key).Get([]byte("marca"))) == "pago"
}

func pacoteBom(t *testing.T) []byte { return hexOuFalha(t, vetorPacote) }

func TestRecebeOK(t *testing.T) {
	c := novoCenario(t)
	antes := c.ctx.GasMeter().GasConsumed()
	a := c.receber(pacoteBom(t))
	if a.Codigo != CodigoOK || a.ID != idAA() || !a.Success() {
		t.Fatalf("ack %+v", a)
	}
	if c.pagar.chamado != 1 || c.pagar.token != tokenTeste || c.pagar.limite != 1_000_000 ||
		c.pagar.pag.Valor.Cmp(big.NewInt(30)) != 0 || c.pagar.pag.Pagador != common.HexToAddress(strings.Repeat("11", 20)) ||
		c.pagar.pag.Recebedor != common.HexToAddress(strings.Repeat("22", 20)) {
		t.Fatalf("chamada ao ERC20: %+v", c.pagar)
	}
	if !c.estadoGravado() {
		t.Fatal("o estado do pagamento (OK) deveria valer")
	}
	if gasto := c.ctx.GasMeter().GasConsumed() - antes; gasto < 50_000 {
		t.Fatalf("o gás do pagamento não foi cobrado do medidor da tx: %d", gasto)
	}
	if !temEvento(c.ctx, "pagamento_executado") || temEvento(c.ctx, "pagamento_recusado") {
		t.Fatal("eventos do pagamento OK")
	}
}

func TestRecebeRecusadoSemSaldoNaoGravaEstado(t *testing.T) {
	c := novoCenario(t)
	c.pagar.pago = false
	a := c.receber(pacoteBom(t))
	if a.Codigo != CodigoRecusado || a.ID != idAA() || a.Success() {
		t.Fatalf("ack %+v", a)
	}
	if c.estadoGravado() {
		t.Fatal("pagar devolveu false: a mudança de estado não pode valer")
	}
	if !temEvento(c.ctx, "pagamento_recusado") || temEvento(c.ctx, "pagamento_executado") {
		t.Fatal("eventos do pagamento recusado")
	}
}

func TestRecebeFalhaDoERC20(t *testing.T) {
	c := novoCenario(t)
	c.pagar.err = errors.New("pagar falhou: execution reverted")
	antes := c.ctx.GasMeter().GasConsumed()
	a := c.receber(pacoteBom(t))
	if a.Codigo != CodigoFalha || a.ID != idAA() {
		t.Fatalf("ack %+v", a)
	}
	if c.estadoGravado() {
		t.Fatal("chamada que falhou não pode deixar estado")
	}
	if c.ctx.GasMeter().GasConsumed()-antes < 50_000 {
		t.Fatal("o gás gasto até a falha também é cobrado")
	}
}

func TestRecebeFormatoNaoChamaOERC20(t *testing.T) {
	c := novoCenario(t)
	a := c.receber(pacoteBom(t)[:127])
	if a.Codigo != CodigoFormato || a.ID != ([32]byte{}) {
		t.Fatalf("tamanho errado: %+v", a)
	}
	sujo := pacoteBom(t)
	sujo[32] = 1
	a = c.receber(sujo)
	if a.Codigo != CodigoFormato || a.ID != idAA() {
		t.Fatalf("endereço sujo: %+v", a)
	}
	a = c.receber(nil)
	if a.Codigo != CodigoFormato {
		t.Fatalf("pacote vazio: %+v", a)
	}
	if c.pagar.chamado != 0 {
		t.Fatal("pacote mal formado chegou ao ERC20")
	}
}

func TestRecebeRotaNaoAutorizada(t *testing.T) {
	c := novoCenario(t)
	c.rota = errors.New("client do Fabric não autorizado")
	a := c.receber(pacoteBom(t))
	if a.Codigo != CodigoFalha || a.ID != idAA() {
		t.Fatalf("ack %+v", a)
	}
	if c.pagar.chamado != 0 {
		t.Fatal("client não autorizado chegou ao ERC20")
	}
}

func TestRecebeSemTokenOuSemPagador(t *testing.T) {
	// sem token no genesis
	key := storetypes.NewKVStoreKey(ModuleName)
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("test")).WithGasMeter(storetypes.NewGasMeter(1_000_000))
	f := &pagadorFalso{key: key, pago: true}
	k := NewKeeper(key, nil).WithPagador(f)
	k.rota = func(sdk.Context, channeltypes.Packet, Config) error { return nil }
	k.SetConfig(ctx, DefaultConfig())
	ack := IBCModule{Keeper: k}.OnRecvPacket(ctx, Version, channeltypes.Packet{Data: pacoteBom(t)}, nil)
	if a := ack.(AckPagamento); a.Codigo != CodigoFalha || f.chamado != 0 {
		t.Fatalf("sem token: %+v, chamadas %d", a, f.chamado)
	}
	// com token, sem pagador
	k = NewKeeper(key, nil)
	k.rota = func(sdk.Context, channeltypes.Packet, Config) error { return nil }
	k.SetToken(ctx, tokenTeste)
	ack = IBCModule{Keeper: k}.OnRecvPacket(ctx, Version, channeltypes.Packet{Data: pacoteBom(t)}, nil)
	if a := ack.(AckPagamento); a.Codigo != CodigoFalha {
		t.Fatalf("sem pagador: %+v", a)
	}
}

func TestEntregaSemRetorno(t *testing.T) {
	// OnAcknowledgementPacket e OnTimeoutPacket seguem erro: o módulo só recebe
	m := IBCModule{}
	if m.OnAcknowledgementPacket(sdk.Context{}, Version, channeltypes.Packet{}, nil, nil) == nil ||
		m.OnTimeoutPacket(sdk.Context{}, Version, channeltypes.Packet{}, nil) == nil {
		t.Fatal("o módulo só recebe")
	}
}

func temEvento(ctx sdk.Context, tipo string) bool {
	for _, e := range ctx.EventManager().Events() {
		if e.Type == tipo {
			return true
		}
	}
	return false
}
