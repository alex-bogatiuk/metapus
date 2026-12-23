package cryptoprofiles

import (
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto/cryptointegrations"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto/rpcconfig"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations/profiles"
)

func tronAPI() profiles.Profile {
	return profiles.Profile{Provider: cryptointegrations.TronAPI, Classify: classify, Authorize: profiles.HeaderKey("TRON-PRO-API-KEY", func(host string) bool {
		provider, ok := rpcconfig.RPCProviderForHost(host)
		return ok && provider == cryptointegrations.TronAPI
	}, tronHeader)}
}
