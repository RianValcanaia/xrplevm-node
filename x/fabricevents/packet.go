package fabricevents

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

const (
	ModuleName = "fabricevents"
	// Porta e versão do canal: as mesmas do PagamentoApp na Besu e do cc_ibc no Fabric.
	PortID = "pagamento"
	// ibc-go v10 casa o prefixo alfanumérico da rota com o identificador da porta.
	RouteKey = "pagamento"
	Version  = "pagamento-1"

	TamanhoPacote = 128 // 4 palavras de 32 bytes: id, pagador, recebedor, valor
	TamanhoAck    = 64  // 2 palavras de 32 bytes: codigo, id
	palavra       = 32
)

// Codigo é o resultado que volta no ack. Os valores são os de docs/pacote_pagamento.md,
// iguais aos do PagamentoApp (Besu) e aos do cc_ordem_ibc (Fabric).
type Codigo uint64

const (
	CodigoOK       Codigo = 0
	CodigoFormato  Codigo = 1
	CodigoRecusado Codigo = 2
	CodigoFalha    Codigo = 3
)

func (c Codigo) String() string {
	switch c {
	case CodigoOK:
		return "OK"
	case CodigoFormato:
		return "FORMATO"
	case CodigoRecusado:
		return "RECUSADO"
	case CodigoFalha:
		return "FALHA"
	}
	return "DESCONHECIDO"
}

// Pagamento é o conteúdo de um pacote bem formado.
type Pagamento struct {
	ID        [32]byte
	Pagador   common.Address
	Recebedor common.Address
	Valor     *big.Int
}

// DecodificarPacote lê abi.encode(bytes32 id, address pagador, address recebedor, uint256 valor).
// Devolve CodigoOK se o pacote é válido. Do contrário, devolve CodigoFormato e, em Pagamento.ID, o id do
// pacote (ou zero se o tamanho está errado), como o PagamentoApp.
func DecodificarPacote(bz []byte) (Pagamento, Codigo) {
	var p Pagamento
	if len(bz) != TamanhoPacote {
		return p, CodigoFormato
	}
	copy(p.ID[:], bz[:palavra])
	// endereço com bits altos sujos não é endereço
	if !zeros(bz[palavra:palavra+12]) || !zeros(bz[2*palavra:2*palavra+12]) {
		return p, CodigoFormato
	}
	p.Pagador = common.BytesToAddress(bz[palavra : 2*palavra])
	p.Recebedor = common.BytesToAddress(bz[2*palavra : 3*palavra])
	p.Valor = new(big.Int).SetBytes(bz[3*palavra:])
	return p, CodigoOK
}

// CodificarPacote é o inverso de DecodificarPacote (usado nos testes e nos vetores).
func CodificarPacote(p Pagamento) []byte {
	bz := make([]byte, TamanhoPacote)
	copy(bz, p.ID[:])
	copy(bz[2*palavra-common.AddressLength:], p.Pagador[:])
	copy(bz[3*palavra-common.AddressLength:], p.Recebedor[:])
	p.Valor.FillBytes(bz[3*palavra:])
	return bz
}

func zeros(bz []byte) bool {
	for _, b := range bz {
		if b != 0 {
			return false
		}
	}
	return true
}

// AckPagamento é o ack do pagamento: abi.encode(uint256 codigo, bytes32 id), 64 bytes crus.
// Implementa exported.Acknowledgement; o ibc-go grava o hash desses mesmos bytes como commitment do ack,
// então o Fabric lê o ack exatamente como o lê da Besu (sem o envelope JSON do ibc-go).
type AckPagamento struct {
	Codigo Codigo
	ID     [32]byte
}

// Success diz ao ibc-go se mantém as mudanças de estado feitas no OnRecvPacket: só no OK
// (nos demais nada foi pago, então não há o que manter).
func (a AckPagamento) Success() bool { return a.Codigo == CodigoOK }

func (a AckPagamento) Acknowledgement() []byte {
	bz := make([]byte, TamanhoAck)
	new(big.Int).SetUint64(uint64(a.Codigo)).FillBytes(bz[:palavra])
	copy(bz[palavra:], a.ID[:])
	return bz
}
