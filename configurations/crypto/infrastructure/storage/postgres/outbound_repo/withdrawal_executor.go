package outbound_repo

import (
	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/outboundapp"
)

func holdExecution(err error) error { return outboundapp.HoldExecution(err) }
