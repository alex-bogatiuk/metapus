package metadata

// PolicyColumn is the identifier field policies check the field by, also for
// an entity that is not registered yet (see FieldDef.PolicyKey).
func (f FieldDef) PolicyColumn() string { return policyKey(f) }
