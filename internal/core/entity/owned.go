package entity

import "github.com/alex-bogatiuk/metapus/internal/core/id"

// Owned is embedded in a subordinate catalog model alongside Catalog.
type Owned struct {
	// Catalog.Owner names the owner: the platform turns the field into a
	// reference to it when it binds the catalog.
	OwnerID id.ID `db:"owner_id" json:"ownerId" binding:"required" meta:"type:id"`
}

func (o *Owned) GetOwnerID() id.ID { return o.OwnerID }
