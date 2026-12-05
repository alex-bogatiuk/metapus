package crypto_worker

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/application/outboundapp"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/documents/crypto_network_operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

func newNetworkOperationCoordinator(repo crypto_network_operation.Repository, service *crypto_network_operation.Service, fees *FeeBudgetManager) *outboundapp.NetworkOperationCoordinator {
	var commands outboundapp.NetworkOperationCommands
	if service != nil {
		commands = service
	}
	var settlement outboundapp.DocumentFeeSettlement
	if fees != nil {
		settlement = fees
	}
	return outboundapp.NewNetworkOperationCoordinator(repo, commands, settlement, activationWorkflowStore{}, tenant.ContextTxManager{}, time.Now)
}
