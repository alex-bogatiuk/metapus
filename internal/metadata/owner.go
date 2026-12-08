package metadata

// BindOwner fills the reference identity and presentation that cannot be
// expressed in the reusable entity.Owned tags.
func BindOwner(def *EntityDef, key, label string) {
	def.Owner = key
	for i := range def.Fields {
		field := &def.Fields[i]
		if field.Name == "ownerId" {
			field.Label = label
			field.Type = TypeReference
			field.ReferenceType = key
			return
		}
	}
}
