package entity

import "github.com/alex-bogatiuk/metapus/internal/core/id"

// Owned is embedded in a subordinate catalog model alongside Catalog.
type Owned struct {
	OwnerID id.ID `db:"owner_id" json:"ownerId" binding:"required"`
}

func (o *Owned) GetOwnerID() id.ID { return o.OwnerID }
