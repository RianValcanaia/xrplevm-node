package fabricevents

import (
	"encoding/json"
	"fmt"

	"cosmossdk.io/core/appmodule"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	"github.com/ethereum/go-ethereum/common"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/spf13/cobra"
)

// Genesis traz a porta, a configuração e o ERC20 em que o módulo paga. Token vazio deixa o módulo sem pagar
// (todo pacote bem formado volta com FALHA) até um genesis com o endereço.
type Genesis struct {
	PortID string `json:"port_id"`
	Config Config `json:"config"`
	Token  string `json:"token"`
}

func (g Genesis) Validate() error {
	if g.PortID != PortID {
		return fmt.Errorf("expected default port %q", PortID)
	}
	if err := g.Config.Validate(); err != nil {
		return err
	}
	if g.Token != "" && !common.IsHexAddress(g.Token) {
		return fmt.Errorf("token deve ser um endereço 0x com 20 bytes")
	}
	return nil
}

type AppModuleBasic struct{}

func (AppModuleBasic) Name() string { return ModuleName }
func (AppModuleBasic) RegisterLegacyAminoCodec(cdc *codec.LegacyAmino) {
	cdc.RegisterConcrete(&MsgUpdateConfig{}, "fabricevents/UpdateConfig", nil)
}
func (AppModuleBasic) RegisterInterfaces(registry codectypes.InterfaceRegistry) {
	registry.RegisterImplementations((*sdk.Msg)(nil), &MsgUpdateConfig{})
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
func (AppModuleBasic) RegisterGRPCGatewayRoutes(client.Context, *runtime.ServeMux) {}
func (AppModuleBasic) DefaultGenesis(codec.JSONCodec) json.RawMessage {
	bz, err := json.Marshal(Genesis{PortID: PortID, Config: DefaultConfig()})
	if err != nil {
		panic(err)
	}
	return bz
}
func (AppModuleBasic) ValidateGenesis(_ codec.JSONCodec, _ client.TxEncodingConfig, bz json.RawMessage) error {
	var g Genesis
	if err := json.Unmarshal(bz, &g); err != nil {
		return err
	}
	return g.Validate()
}
func (AppModuleBasic) GetTxCmd() *cobra.Command { return newTxCmd() }
func (AppModuleBasic) GetQueryCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "fabric-events", Short: "Pagamentos vindos do Fabric por IBC"}
	cmd.AddCommand(newConfigQueryCmd())
	cmd.AddCommand(&cobra.Command{Use: "operator", Short: "Imprime o endereço EVM do módulo, que deve ser o operador do ERC20", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), OperadorEVM().Hex())
		return err
	}})
	cmd.AddCommand(&cobra.Command{Use: "authority", Short: "Print the governance authority address", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), ConfigAuthority())
		return err
	}})
	return cmd
}

type AppModule struct {
	AppModuleBasic
	Keeper   Keeper
	Accounts authkeeper.AccountKeeper
}

var _ module.HasGenesis = AppModule{}
var _ appmodule.AppModule = AppModule{}

func NewAppModule(k Keeper, accounts authkeeper.AccountKeeper) AppModule {
	return AppModule{Keeper: k, Accounts: accounts}
}
func (AppModule) IsOnePerModuleType()      {}
func (AppModule) IsAppModule()             {}
func (AppModule) ConsensusVersion() uint64 { return 1 }
func (am AppModule) RegisterServices(cfg module.Configurator) {
	RegisterMsgServer(cfg.MsgServer(), configMsgServer{keeper: am.Keeper})
}
func (am AppModule) InitGenesis(ctx sdk.Context, _ codec.JSONCodec, bz json.RawMessage) {
	var g Genesis
	if err := json.Unmarshal(bz, &g); err != nil {
		panic(err)
	}
	if err := g.Validate(); err != nil {
		panic(err)
	}
	am.Keeper.SetConfig(ctx, g.Config)
	am.Keeper.SetPort(ctx, g.PortID)
	if g.Token != "" {
		am.Keeper.SetToken(ctx, common.HexToAddress(g.Token))
	}
	am.Accounts.GetModuleAccount(ctx, ModuleName)
}
func (am AppModule) ExportGenesis(ctx sdk.Context, _ codec.JSONCodec) json.RawMessage {
	g := Genesis{PortID: am.Keeper.Port(ctx), Config: am.Keeper.Config(ctx)}
	if token, ok := am.Keeper.Token(ctx); ok {
		g.Token = token.Hex()
	}
	bz, err := json.Marshal(g)
	if err != nil {
		panic(err)
	}
	return bz
}
