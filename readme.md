# XRPL EVM Sidechain Node — Fork

Este repositório é um fork do [`xrplevm/node`](https://github.com/xrplevm/node), adaptado para os testes de interoperabilidade do projeto.

## Light client Besu/QBFT

O fork incorpora um light client IBC para redes Besu com consenso QBFT, compatível com IBC-Go v10. A implementação permite que a XRPL EVM Sidechain:

- registre o cliente `hb-qbft`;
- valide cabeçalhos e assinaturas do conjunto de validadores QBFT;
- mantenha os estados de cliente e consenso necessários pelo IBC.

O código está em [`lightclients/besu-qbft`](lightclients/besu-qbft).

## Light client Fabric/MSP

O fork também incorpora um light client IBC para redes Hyperledger Fabric. A implementação permite que a XRPL EVM Sidechain:

- registre o cliente `fabric-msp`;
- valide identidades, certificados e políticas de endosso MSP;
- verifique compromissos IBC presentes nos read-write sets endossados pelo chaincode.

O código está em [`lightclients/fabric-msp`](lightclients/fabric-msp).

## Aplicação Fabric Events (pagamento)

O módulo [`x/fabricevents`](x/fabricevents) recebe pacotes IBC na porta `pagamento` (canal
`pagamento-1`, UNORDERED). O pacote tem 128 bytes, `abi.encode(bytes32 id, address pagador,
address recebedor, uint256 valor)`; o módulo chama `pagar(pagador, recebedor, valor)` no
ERC20 configurado no genesis, como operador, e devolve um ack de 64 bytes crus,
`abi.encode(uint256 codigo, bytes32 id)`, de sucesso ou de falha. Sem assinatura, sem VP e sem
nonce. Detalhes e o que mudou em relação ao commit original em
[`x/fabricevents/PAGAMENTO.md`](x/fabricevents/PAGAMENTO.md).

Os clients Fabric permitidos e o limite de gas são parâmetros on-chain. Sem clients
autorizados, todo pacote bem formado volta com `FALHA`. `exrpd tx fabric-events update-config`
submete uma proposta de governança para alterá-los; `exrpd query fabric-events config` mostra os
parâmetros, `authority` a autoridade e `operator` o endereço EVM do módulo (o operador do ERC20).
