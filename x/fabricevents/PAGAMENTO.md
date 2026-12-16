# Pagamento Fabric → XRPL EVM

O módulo recebe pacotes IBC do Fabric e paga em um ERC20, sem transação assinada. O formato do pacote e do
ack é o do repositório IC_AINA27 (`docs/pacote_pagamento.md`), igual ao do `PagamentoApp` da Besu.

## Pacote e ack

- Porta `pagamento`, versão `pagamento-1`, canal UNORDERED (as mesmas do `PagamentoApp` e do `cc_ibc`).
- Pacote: 128 bytes, `abi.encode(bytes32 id, address pagador, address recebedor, uint256 valor)`.
- Ack: 64 bytes crus, `abi.encode(uint256 codigo, bytes32 id)`. O módulo devolve `AckPagamento`
  (implementa `exported.Acknowledgement`), cujos bytes são esses 64, **sem o envelope JSON** do ibc-go: o commitment
  do ack é o hash deles e o Fabric lê o ack como lê o da Besu. Nunca devolve o ack de erro do ibc-go.
- Códigos: `OK` 0, `FORMATO` 1 (tamanho ≠ 128 ou bits altos em endereço; `id` do pacote, ou zero se o tamanho está
  errado), `RECUSADO` 2 (`pagar` devolveu `false`), `FALHA` 3 (a chamada falhou, token não configurado, client do
  Fabric não autorizado ou canal inválido). `TIMEOUT` 100 só existe no Fabric.
- `Success()` do ack é verdadeiro só no `OK`: o ibc-go descarta as mudanças de estado dos demais (nenhum pagou).
- Eventos: `pagamento_executado` (`id_ordem`, `pagador`, `recebedor`, `valor`) e `pagamento_recusado` (`id_ordem`,
  `codigo`), equivalentes a `PagamentoExecutado`/`PagamentoRecusado` da Besu.

## Como paga

`EVMPagador` chama `pagar` pelo keeper da EVM (`ApplyMessage`, commit, interna, preço de gás zero) a partir da
**conta do módulo**, cujo endereço EVM (`exrpd query fabric-events operator`) deve ser o `operador` do
`PagamentoERC20` (`definirOperador`, uma única vez). A execução roda num contexto em cache com medidor próprio e
limite de gás da configuração; o gás gasto é cobrado depois do medidor da tx do relayer, com sucesso ou falha. Não
usa `CallEVM`, que zera o medidor e consome todo o gás quando a chamada falha.

O endereço do ERC20 vem do **genesis** (`token`) e não muda depois, como o `immutable token` do `PagamentoApp`.
Como o ERC20 é implantado por transação (mesmo bytecode da Besu), o endereço é o previsível `CREATE(implantador,
nonce)`. Sem `token`, todo pacote bem formado volta com `FALHA`.

Não há deduplicação por `id`: quem garante que um pacote só é entregue uma vez é o IBC (recibo), e quem garante que
um `id` só vira um pacote é o Fabric.

## O que mudou em relação ao commit original (`0008233`)

Removido: pacote JSON versão 3 (`id_pedido`, VP W3C), transação Ethereum assinada (`signed_transaction*.go`,
validação de assinatura, chain ID, nonce e taxas do ante-handler), memória de replay (`signed_order/`, `signed_tx/`,
`order/`…), consultas `exrpd query fabric-events transaction|payment`, namespace JSON-RPC `fabric`
(`cmd/exrpd/cmd/fabric_rpc.go`), `Genesis.Entries`. Porta `fabric-events` e versão `fabric-events-1` viraram
`pagamento` e `pagamento-1`.

Mantido: governança de `AllowedClientIDs` e `GasLimit` (`MsgUpdateConfig`), a checagem de que o client do canal é um
client Fabric autorizado (sem o teste do `source_chain_id`, que o pacote novo não traz), módulo só de recebimento
(`OnAcknowledgementPacket` e `OnTimeoutPacket` devolvem erro).

Diferença deliberada em relação à Besu: a XRPL EVM só executa para client Fabric autorizado por governança; o
`PagamentoApp` não tem essa lista. É uma configuração de implantação, não do caminho do pagamento.

## Testes

`go test ./x/fabricevents/` (unitários, com dupla do ERC20) e `go test -tags=test ./x/fabricevents/` (inclui
`pagador_evm_test.go`, que implanta o `PagamentoERC20` de `testdata/` — o mesmo bytecode do IC_AINA27, hash do código
implantado `0x6b76e29d…2ebd` — no app real e passa pelo `EVMPagador` e pelo `OnRecvPacket`). **Não coberto aqui:** a
checagem de canal/connection/client (`rotaValida`, precisa de um keeper do IBC com handshake): fica para o smoke da T10.
