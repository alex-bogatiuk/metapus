package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// SettingsGroupRepo keeps the values of a configuration's settings groups in
// sys_configuration_settings.
type SettingsGroupRepo struct {
	// table names the table of a reference type; empty for an unknown one.
	table func(refType string) string
}

var _ settings.GroupStore = (*SettingsGroupRepo)(nil)

// NewSettingsGroupRepo creates the store; table names the table a reference
// type is kept in.
func NewSettingsGroupRepo(table func(refType string) string) *SettingsGroupRepo {
	return &SettingsGroupRepo{table: table}
}

// Load reads the values of a group; a group that was never saved is empty.
func (*SettingsGroupRepo) Load(ctx context.Context, key string) (settings.Stored, error) {
	var stored settings.Stored
	var data []byte
	err := MustGetTxManager(ctx).GetQuerier(ctx).
		QueryRow(ctx, `SELECT data, version FROM sys_configuration_settings WHERE key = $1`, key).Scan(&data, &stored.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return stored, nil
	}
	if err != nil {
		return stored, fmt.Errorf("read settings %s: %w", key, err)
	}
	stored.Values = data
	return stored, nil
}

// Save writes the values of a group if its version is still version.
func (*SettingsGroupRepo) Save(ctx context.Context, key string, values json.RawMessage, version int) error {
	query := `UPDATE sys_configuration_settings
		SET data = $2, version = version + 1, updated_at = now(), updated_by = NULLIF($3, '')::uuid
		WHERE key = $1 AND version = $4`
	args := []any{key, []byte(values), appctx.GetUserID(ctx), version}
	if version == 0 {
		query = `INSERT INTO sys_configuration_settings (key, data, version, updated_by)
			VALUES ($1, $2, 1, NULLIF($3, '')::uuid) ON CONFLICT (key) DO NOTHING`
		args = args[:3]
	}
	tag, err := MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("write settings %s: %w", key, err)
	}
	if tag.RowsAffected() == 0 {
		return apperror.NewConcurrentModification("settings", key)
	}
	return nil
}

// LockReference checks and locks the object a field refers to.
func (r *SettingsGroupRepo) LockReference(ctx context.Context, ref settings.Reference, target id.ID) error {
	table := r.table(ref.Type)
	if table == "" {
		return fmt.Errorf("settings field %s refers to unknown type %q", ref.Field, ref.Type)
	}
	return LockTypedReferences(ctx, table, map[id.ID]string{target: ref.Field}, id.ID{}, MissingObject)
}

// settingReference is a field of a settings group that may refer to a target.
type settingReference struct {
	settings.Reference
	group settings.GroupDefinition
}

// settingReferences lists the fields of groups that refer to target's table.
func settingReferences(reg *metadata.Registry, groups []settings.DeclaredGroup, target metadata.EntityDef) []settingReference {
	var found []settingReference
	for _, group := range groups {
		for _, ref := range group.References() {
			if def, ok := referenceMetadata(reg, ref.Type); ok && deriveTableName(def) == deriveTableName(target) {
				found = append(found, settingReference{Reference: ref, group: group.Definition()})
			}
		}
	}
	return found
}

// source names the group for people.
func (r settingReference) source() string { return "Настройки: " + r.group.Label }

// query selects those of ids the field refers to with their count. A value
// the tenant has not saved is the default of the declaration.
func (r settingReference) query(ids []id.ID) (string, []any) {
	return `SELECT v.target, count(*) FROM (
			SELECT CASE WHEN s.data ? $2 THEN (s.data ->> $2)::uuid ELSE $3::uuid END AS target
			FROM (SELECT 1) one LEFT JOIN sys_configuration_settings s ON s.key = $1
		) v WHERE v.target = ANY($4) GROUP BY v.target`, []any{r.group.Key, r.Field, r.Default, ids}
}

// used reports whether the field refers to target.
func (r settingReference) used(ctx context.Context, target id.ID) (bool, error) {
	query, args := r.query([]id.ID{target})
	var found id.ID
	var count int64
	err := MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, query, args...).Scan(&found, &count)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find references in settings %s: %w", r.group.Key, err)
	}
	return true, nil
}
