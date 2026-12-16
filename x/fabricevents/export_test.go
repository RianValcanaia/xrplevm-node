package fabricevents

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
)

// ComRota troca a checagem de rota/client (que precisa do keeper do IBC) nos testes de pacote externo.
func (k Keeper) ComRota(f func(sdk.Context, channeltypes.Packet, Config) error) Keeper {
	k.rota = f
	return k
}
