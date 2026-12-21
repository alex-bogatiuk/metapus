package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

// PrintTemplateRepo keeps the tenant's own templates of print forms in
// sys_print_templates of the tenant database bound to the context.
type PrintTemplateRepo struct{}

var _ printing.TemplateOverrideStore = PrintTemplateRepo{}

const _printTemplateColumns = `entity_key, form_name, body, version, updated_by, updated_at`

func scanPrintTemplate(row pgx.Row) (printing.TemplateOverride, error) {
	var t printing.TemplateOverride
	err := row.Scan(&t.EntityKey, &t.FormName, &t.Body, &t.Version, &t.UpdatedBy, &t.UpdatedAt)
	return t, err
}

func (PrintTemplateRepo) Get(ctx context.Context, entityKey, formName string) (*printing.TemplateOverride, error) {
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	t, err := scanPrintTemplate(q.QueryRow(ctx,
		`SELECT `+_printTemplateColumns+` FROM sys_print_templates WHERE entity_key = $1 AND form_name = $2`, entityKey, formName))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read print template: %w", err)
	}
	return &t, nil
}

func (PrintTemplateRepo) List(ctx context.Context) ([]printing.TemplateOverride, error) {
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT `+_printTemplateColumns+` FROM sys_print_templates ORDER BY entity_key, form_name`)
	if err != nil {
		return nil, fmt.Errorf("read print templates: %w", err)
	}
	defer rows.Close()
	var out []printing.TemplateOverride
	for rows.Next() {
		t, err := scanPrintTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan print template: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read print templates: %w", err)
	}
	return out, nil
}

func (PrintTemplateRepo) Save(ctx context.Context, t printing.TemplateOverride, expected int) (int, error) {
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	var version int
	var err error
	if expected == 0 {
		err = q.QueryRow(ctx, `
			INSERT INTO sys_print_templates (entity_key, form_name, body, version, updated_by, updated_at)
			VALUES ($1, $2, $3, 1, $4, now())
			ON CONFLICT (entity_key, form_name) DO NOTHING
			RETURNING version`, t.EntityKey, t.FormName, t.Body, t.UpdatedBy).Scan(&version)
	} else {
		err = q.QueryRow(ctx, `
			UPDATE sys_print_templates SET body = $3, version = version + 1, updated_by = $4, updated_at = now()
			WHERE entity_key = $1 AND form_name = $2 AND version = $5
			RETURNING version`, t.EntityKey, t.FormName, t.Body, t.UpdatedBy, expected).Scan(&version)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, printing.ErrTemplateChanged
	}
	if err != nil {
		return 0, fmt.Errorf("write print template: %w", err)
	}
	return version, nil
}

func (PrintTemplateRepo) Delete(ctx context.Context, entityKey, formName string, expected int) error {
	q := MustGetTxManager(ctx).GetQuerier(ctx)
	tag, err := q.Exec(ctx, `DELETE FROM sys_print_templates WHERE entity_key = $1 AND form_name = $2 AND version = $3`,
		entityKey, formName, expected)
	if err != nil {
		return fmt.Errorf("delete print template: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return printing.ErrTemplateChanged
	}
	return nil
}
