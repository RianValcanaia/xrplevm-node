package fabricevents

import (
	"encoding/json"
	"testing"

	storetypes "cosmossdk.io/store/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	"github.com/ethereum/go-ethereum/common"
)

func TestDefaultGenesisAndExportPort(t *testing.T) {
	var genesis Genesis
	if err := json.Unmarshal((AppModuleBasic{}).DefaultGenesis(nil), &genesis); err != nil {
		t.Fatal(err)
	}
	if genesis.PortID != "pagamento" {
		t.Fatalf("default port: %q", genesis.PortID)
	}
	if err := genesis.Validate(); err != nil {
		t.Fatal(err)
	}
	key := storetypes.NewKVStoreKey(ModuleName)
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("test"))
	k := NewKeeper(key, nil)
	k.SetPort(ctx, genesis.PortID)
	k.SetConfig(ctx, genesis.Config)
	if err := json.Unmarshal((AppModule{Keeper: k}).ExportGenesis(ctx, nil), &genesis); err != nil {
		t.Fatal(err)
	}
	if genesis.PortID != PortID {
		t.Fatalf("port must be exported: %+v", genesis)
	}
	genesis.PortID = "transfer"
	if err := genesis.Validate(); err == nil {
		t.Fatal("unexpected port accepted")
	}
}

func TestGenesisToken(t *testing.T) {
	g := Genesis{PortID: PortID, Config: DefaultConfig()}
	if err := g.Validate(); err != nil {
		t.Fatal("token vazio deve valer (módulo sem pagar):", err)
	}
	g.Token = "0x1111111111111111111111111111111111111111"
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, ruim := range []string{"0x1234", "1111111111111111111111111111111111111111zz", "xyz"} {
		g.Token = ruim
		if g.Validate() == nil {
			t.Fatalf("token %q aceito", ruim)
		}
	}
	key := storetypes.NewKVStoreKey(ModuleName)
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("test"))
	k := NewKeeper(key, nil)
	if _, ok := k.Token(ctx); ok {
		t.Fatal("token sem genesis")
	}
	k.SetPort(ctx, PortID)
	k.SetConfig(ctx, DefaultConfig())
	k.SetToken(ctx, common.HexToAddress("0x1111111111111111111111111111111111111111"))
	var out Genesis
	if err := json.Unmarshal((AppModule{Keeper: k}).ExportGenesis(ctx, nil), &out); err != nil {
		t.Fatal(err)
	}
	if out.Token != "0x1111111111111111111111111111111111111111" {
		t.Fatalf("token exportado: %q", out.Token)
	}
}
