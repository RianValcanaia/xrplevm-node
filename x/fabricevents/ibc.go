package fabricevents

import (
	"encoding/hex"
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	porttypes "github.com/cosmos/ibc-go/v10/modules/core/05-port/types"
	"github.com/cosmos/ibc-go/v10/modules/core/exported"
)

type IBCModule struct{ Keeper Keeper }

var _ porttypes.IBCModule = IBCModule{}

func validateChannel(order channeltypes.Order, port string, cp channeltypes.Counterparty, version string) error {
	if order != channeltypes.UNORDERED || port != PortID || cp.PortId != PortID || (version != "" && version != Version) {
		return fmt.Errorf("expected unordered pagamento / pagamento-1 channel")
	}
	return nil
}
func (IBCModule) OnChanOpenInit(_ sdk.Context, order channeltypes.Order, _ []string, port, _ string, cp channeltypes.Counterparty, version string) (string, error) {
	return Version, validateChannel(order, port, cp, version)
}
func (m IBCModule) OnChanOpenTry(ctx sdk.Context, order channeltypes.Order, hops []string, port, channel string, cp channeltypes.Counterparty, version string) (string, error) {
	if version != Version {
		return "", fmt.Errorf("unsupported counterparty version")
	}
	return m.OnChanOpenInit(ctx, order, hops, port, channel, cp, version)
}
func (IBCModule) OnChanOpenAck(_ sdk.Context, _, _, _, version string) error {
	if version != Version {
		return fmt.Errorf("unsupported counterparty version")
	}
	return nil
}
func (IBCModule) OnChanOpenConfirm(sdk.Context, string, string) error  { return nil }
func (IBCModule) OnChanCloseInit(sdk.Context, string, string) error    { return nil }
func (IBCModule) OnChanCloseConfirm(sdk.Context, string, string) error { return nil }

// OnRecvPacket executa o pagamento e devolve sempre um ack de 64 bytes crus (abi.encode(codigo, id)), de
// sucesso ou de falha, como o PagamentoApp na Besu. Nunca devolve o ack de erro do ibc-go.
func (m IBCModule) OnRecvPacket(ctx sdk.Context, _ string, packet channeltypes.Packet, _ sdk.AccAddress) exported.Acknowledgement {
	p, codigo := DecodificarPacote(packet.Data)
	if codigo == CodigoOK {
		codigo = m.Keeper.executar(ctx, packet, p)
	}
	ack := AckPagamento{Codigo: codigo, ID: p.ID}
	if codigo == CodigoOK {
		ctx.EventManager().EmitEvent(sdk.NewEvent("pagamento_executado",
			sdk.NewAttribute("id_ordem", hexID(p.ID)), sdk.NewAttribute("pagador", p.Pagador.Hex()),
			sdk.NewAttribute("recebedor", p.Recebedor.Hex()), sdk.NewAttribute("valor", p.Valor.String())))
	} else {
		ctx.EventManager().EmitEvent(sdk.NewEvent("pagamento_recusado",
			sdk.NewAttribute("id_ordem", hexID(p.ID)), sdk.NewAttribute("codigo", codigo.String())))
	}
	return ack
}

// executar valida a rota, chama o ERC20 e devolve o código do ack. O gás da chamada é medido à parte e cobrado
// do medidor da tx do relayer no fim; as mudanças de estado só valem se o ERC20 pagou.
func (k Keeper) executar(ctx sdk.Context, packet channeltypes.Packet, p Pagamento) Codigo {
	cfg := k.Config(ctx)
	rota := k.rota
	if rota == nil {
		rota = k.rotaValida
	}
	if err := rota(ctx, packet, cfg); err != nil {
		return CodigoFalha
	}
	token, ok := k.Token(ctx)
	if !ok || k.pagador == nil {
		return CodigoFalha
	}
	work, write := ctx.CacheContext()
	work = work.WithGasMeter(evmtypes.NewInfiniteGasMeterWithLimit(cfg.GasLimit))
	pago, err := k.pagador.Pagar(work, token, p, cfg.GasLimit)
	ctx.GasMeter().ConsumeGas(work.GasMeter().GasConsumed(), "pagamento")
	if err != nil {
		return CodigoFalha
	}
	if !pago {
		return CodigoRecusado
	}
	write()
	return CodigoOK
}

func hexID(id [32]byte) string { return "0x" + hex.EncodeToString(id[:]) }
func (IBCModule) OnAcknowledgementPacket(sdk.Context, string, channeltypes.Packet, []byte, sdk.AccAddress) error {
	return fmt.Errorf("XRPL fabric-events is receive-only")
}
func (IBCModule) OnTimeoutPacket(sdk.Context, string, channeltypes.Packet, sdk.AccAddress) error {
	return fmt.Errorf("XRPL fabric-events is receive-only")
}
