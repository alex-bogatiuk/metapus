package service_bay

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

var Definition = entity.Definition{
	Key: "service_bay", Name: "ServiceBay", Route: "service-bays", Table: "cat_service_bays",
	Owner: workshop.Definition.Key, Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "SB"},
}

type ServiceBay struct {
	entity.Catalog
	entity.Owned
}

func (ServiceBay) EntityDefinition() entity.Definition { return Definition }
