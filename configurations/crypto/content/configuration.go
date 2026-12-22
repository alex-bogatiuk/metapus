package content

import (
	"io/fs"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto/cryptointegrations"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/crypto_integration_repo"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/cryptoschema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/contracts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
)

// CryptoName is the crypto-processing configuration's name.
const CryptoName = cryptoschema.Name

// Crypto returns the crypto-processing configuration. svc are the runtime
// services some of its documents use (Services); the zero value describes the
// configuration for contract generation, permission sync and migrations.
func Crypto(svc Services) configuration.Configuration { return cryptoConfiguration{services: svc} }

type cryptoConfiguration struct{ services Services }

func (cryptoConfiguration) Name() string { return CryptoName }

// APIVersion declares the platform SDK version used by the crypto configuration.
func (cryptoConfiguration) APIVersion() string { return "11.10.0" }

func (c cryptoConfiguration) Register(reg *v1.FactoryRegistry) { register(reg, c.services) }

func (cryptoConfiguration) RouteContracts() []contracts.Bundle {
	return []contracts.Bundle{cryptohttp.HTTPContracts()}
}

func (cryptoConfiguration) Migrations() fs.FS {
	return cryptoschema.Migrations()
}

// MetaMigrations are the tables that find the tenant of a merchant API key, a
// checkout link or a checkout domain (configuration.MetaMigrator).
func (cryptoConfiguration) MetaMigrations() fs.FS { return cryptoschema.MetaMigrations() }

func (cryptoConfiguration) IntegrationCatalog() *integrations.Catalog {
	return cryptointegrations.Catalog()
}

func (cryptoConfiguration) PoolConsumers() []integrations.PoolConsumer {
	return []integrations.PoolConsumer{crypto_integration_repo.RPCPoolConsumer{}}
}
