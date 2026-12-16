package fabricevents

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	portkeeper "github.com/cosmos/ibc-go/v10/modules/core/05-port/keeper"
	porttypes "github.com/cosmos/ibc-go/v10/modules/core/05-port/types"
	"github.com/ethereum/go-ethereum/common"
)

// Vetores de docs/pacote_pagamento.md do repositório IC_AINA27 (os mesmos do PagamentoApp em Solidity e do
// cc_ordem_ibc em Go): id = 0xaa…aa, pagador = 0x11…11, recebedor = 0x22…22, valor = 30.
const (
	vetorPacote = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
		"0000000000000000000000001111111111111111111111111111111111111111" +
		"0000000000000000000000002222222222222222222222222222222222222222" +
		"000000000000000000000000000000000000000000000000000000000000001e"
	vetorAckOK = "0000000000000000000000000000000000000000000000000000000000000000" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	vetorAck2 = "0000000000000000000000000000000000000000000000000000000000000002" +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func idAA() (id [32]byte) { return [32]byte(bytes.Repeat([]byte{0xaa}, 32)) }

func hexOuFalha(t *testing.T, s string) []byte {
	t.Helper()
	bz, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return bz
}

func TestDecodificarPacoteVetorDoDocumento(t *testing.T) {
	p, c := DecodificarPacote(hexOuFalha(t, vetorPacote))
	if c != CodigoOK {
		t.Fatalf("codigo %v", c)
	}
	if p.ID != idAA() || p.Pagador != common.HexToAddress(strings.Repeat("11", 20)) ||
		p.Recebedor != common.HexToAddress(strings.Repeat("22", 20)) || p.Valor.Cmp(big.NewInt(30)) != 0 {
		t.Fatalf("pacote lido errado: %+v", p)
	}
	if got := hex.EncodeToString(CodificarPacote(p)); got != vetorPacote {
		t.Fatalf("CodificarPacote difere do vetor:\n%s", got)
	}
}

func TestDecodificarPacoteValorMaximo(t *testing.T) {
	bz := hexOuFalha(t, vetorPacote)
	copy(bz[96:], bytes.Repeat([]byte{0xff}, 32))
	p, c := DecodificarPacote(bz)
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	if c != CodigoOK || p.Valor.Cmp(max) != 0 {
		t.Fatalf("valor 2^256-1: codigo %v valor %v", c, p.Valor)
	}
	if !bytes.Equal(CodificarPacote(p), bz) {
		t.Fatal("ida e volta com 2^256-1 difere")
	}
}

func TestDecodificarPacoteFormato(t *testing.T) {
	bom := hexOuFalha(t, vetorPacote)
	for _, tam := range []int{0, 1, 96, 127, 129, 160} {
		p, c := DecodificarPacote(append(bom[:0:0], make([]byte, tam)...))
		if c != CodigoFormato || p.ID != ([32]byte{}) {
			t.Fatalf("tamanho %d: codigo %v id %x (esperava FORMATO com id zero)", tam, c, p.ID)
		}
	}
	// com tamanho 128, o id volta no ack mesmo com endereço sujo (como o PagamentoApp)
	for _, palavra := range []int{1, 2} {
		sujo := append(bom[:0:0], bom...)
		sujo[palavra*32] = 0x01
		p, c := DecodificarPacote(sujo)
		if c != CodigoFormato || p.ID != idAA() {
			t.Fatalf("endereço sujo na palavra %d: codigo %v id %x", palavra, c, p.ID)
		}
		sujo = append(bom[:0:0], bom...)
		sujo[palavra*32+11] = 0x80
		if _, c := DecodificarPacote(sujo); c != CodigoFormato {
			t.Fatalf("bit alto no byte 11 da palavra %d aceito", palavra)
		}
	}
}

func TestAckVetoresEPropriedades(t *testing.T) {
	if got := hex.EncodeToString(AckPagamento{CodigoOK, idAA()}.Acknowledgement()); got != vetorAckOK {
		t.Fatalf("ack OK:\n%s", got)
	}
	if got := hex.EncodeToString(AckPagamento{CodigoRecusado, idAA()}.Acknowledgement()); got != vetorAck2 {
		t.Fatalf("ack 2:\n%s", got)
	}
	for _, c := range []Codigo{CodigoOK, CodigoFormato, CodigoRecusado, CodigoFalha} {
		a := AckPagamento{Codigo: c}
		if len(a.Acknowledgement()) != TamanhoAck {
			t.Fatalf("ack %v com %d bytes", c, len(a.Acknowledgement()))
		}
		if a.Success() != (c == CodigoOK) {
			t.Fatalf("Success() de %v = %v", c, a.Success())
		}
	}
	if CodigoOK != 0 || CodigoFormato != 1 || CodigoRecusado != 2 || CodigoFalha != 3 {
		t.Fatal("códigos diferem de docs/pacote_pagamento.md")
	}
}

func TestPortaEVersaoSaoAsDoPagamentoApp(t *testing.T) {
	if PortID != "pagamento" || Version != "pagamento-1" {
		t.Fatalf("porta %q versão %q", PortID, Version)
	}
	r := porttypes.NewRouter().AddRoute(RouteKey, IBCModule{})
	k := portkeeper.NewKeeper()
	k.Router = r
	if _, ok := k.Route(PortID); !ok {
		t.Fatal("a porta pagamento não tem rota")
	}
	if err := validateChannel(channeltypes.UNORDERED, PortID, channeltypes.Counterparty{PortId: PortID}, Version); err != nil {
		t.Fatal(err)
	}
	if err := validateChannel(channeltypes.ORDERED, PortID, channeltypes.Counterparty{PortId: PortID}, Version); err == nil {
		t.Fatal("canal ordenado aceito")
	}
	if err := validateChannel(channeltypes.UNORDERED, PortID, channeltypes.Counterparty{PortId: "transfer"}, "ics20-1"); err == nil {
		t.Fatal("canal de transferência aceito")
	}
}
