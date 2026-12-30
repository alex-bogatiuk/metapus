//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestRelatedDocRepoStopsAtUnregisteredBasis(t *testing.T) {
	ctx, txm := relatedDocIntegrationContext(t)
	errRollback := errors.New("rollback related document fixture")
	var result *domain.RelatedDocumentsResult

	err := txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		documentID := id.New()
		_, err := txm.GetQuerier(txCtx).Exec(txCtx, `
			INSERT INTO doc_crypto_sweeps(
				id, number, token_id, hot_wallet_id, basis_type, basis_id
			) VALUES ($1, 'CS-RELATED-1', $2, $3, 'InternalSweepWorkflow', $4)
		`, documentID, id.New(), id.New(), id.New())
		if err != nil {
			return err
		}

		registry := metadata.NewRegistry()
		registry.Register(cryptoSweepRelatedDef())
		txCtx = readaccess.WithService(appctx.WithUser(txCtx, &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:crypto_sweep:read"}}), NewAuthorizedReadService(registry, nil))
		result, err = NewRelatedDocRepo(registry).FindRelatedDocuments(txCtx, domain.RelatedDocumentsRequest{
			EntityName: "CryptoSweep",
			EntityID:   documentID,
		})
		if err != nil {
			return err
		}
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
	require.NotNil(t, result)
	require.NotNil(t, result.Tree)
	require.Equal(t, "CryptoSweep", result.Tree.EntityName)
	require.True(t, result.Tree.IsCurrent)
	require.Empty(t, result.Tree.Children)
}

func TestRelatedDocRepoReturnsChildQueryErrors(t *testing.T) {
	ctx, txm := relatedDocIntegrationContext(t)
	errRollback := errors.New("rollback related document fixture")
	var findErr error

	err := txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		documentID := id.New()
		_, err := txm.GetQuerier(txCtx).Exec(txCtx, `
			INSERT INTO doc_crypto_sweeps(id, number, token_id, hot_wallet_id)
			VALUES ($1, 'CS-RELATED-2', $2, $3)
		`, documentID, id.New(), id.New())
		if err != nil {
			return err
		}

		registry := metadata.NewRegistry()
		registry.Register(cryptoSweepRelatedDef())
		registry.Register(metadata.EntityDef{
			Name:        "MissingDocument",
			Fields:      []metadata.FieldDef{{DBColumn: "basis", Type: metadata.TypeTypedRef}},
			Key:         "missing_document",
			Type:        metadata.TypeDocument,
			TableName:   "doc_missing_related_documents",
			RoutePrefix: "missing-document",
		})
		_, findErr = NewRelatedDocRepo(registry).FindRelatedDocuments(txCtx, domain.RelatedDocumentsRequest{
			EntityName: "CryptoSweep",
			EntityID:   documentID,
		})
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
	require.ErrorContains(t, findErr, "query related document children")
}

func relatedDocIntegrationContext(t *testing.T) (context.Context, *TxManager) {
	t.Helper()
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Fatal("METAPUS_TEST_DATABASE_DSN is required for integration tests")
	}
	ctx := security.WithSystemScope(context.Background())
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	txm := NewTxManagerFromRawPool(pool)
	return tenant.WithTxManager(ctx, txm), txm
}

func cryptoSweepRelatedDef() metadata.EntityDef {
	return metadata.EntityDef{
		Name:           "CryptoSweep",
		Key:            "crypto_sweep",
		Type:           metadata.TypeDocument,
		TableName:      "doc_crypto_sweeps",
		RoutePrefix:    "crypto-sweep",
		ReadPermission: "document:crypto_sweep:read",
		ReadModel:      relatedSweepPresentation{},
		Fields: []metadata.FieldDef{
			{Name: "id", DBColumn: "id"},
			{Name: "number", DBColumn: "number"},
			{Name: "basis", DBColumn: "basis", Type: metadata.TypeTypedRef},
		},
		Presentation: metadata.Presentation{
			Singular: "Крипто-свип",
			Plural:   "Крипто-свипы",
		},
	}
}

type relatedSweepPresentation struct {
	ID     id.ID           `db:"id" json:"id"`
	Number string          `db:"number" json:"number"`
	Basis  entity.TypedRef `db:"basis" json:"basis"`
}

func (p *relatedSweepPresentation) GetID() id.ID { return p.ID }

type relatedTreeDoc struct {
	ID           id.ID           `db:"id" json:"id"`
	Number       string          `db:"number" json:"number"`
	Date         time.Time       `db:"date" json:"date"`
	Posted       bool            `db:"posted" json:"posted"`
	DeletionMark bool            `db:"deletion_mark" json:"deletionMark"`
	Basis        entity.TypedRef `db:"basis" json:"basis"`
}

func (d *relatedTreeDoc) GetID() id.ID { return d.ID }

type relatedNoteDoc struct {
	ID           id.ID     `db:"id" json:"id"`
	Number       string    `db:"number" json:"number"`
	Date         time.Time `db:"date" json:"date"`
	Posted       bool      `db:"posted" json:"posted"`
	DeletionMark bool      `db:"deletion_mark" json:"deletionMark"`
	OrderID      *id.ID    `db:"order_id" json:"orderId"`
}

func (d *relatedNoteDoc) GetID() id.ID { return d.ID }

func TestRelatedDocRepoBasisSubordinationTree(t *testing.T) {
	ctx, txm := relatedDocIntegrationContext(t)
	errRollback := errors.New("rollback basis tree fixture")

	err := txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		q := txm.GetQuerier(txCtx)
		_, err := q.Exec(txCtx, `
			CREATE TEMP TABLE doc_rel_order(
				id uuid PRIMARY KEY, number text NOT NULL, date timestamptz NOT NULL,
				posted bool NOT NULL DEFAULT false, deletion_mark bool NOT NULL DEFAULT false,
				basis_type text, basis_id uuid
			) ON COMMIT DROP;
			CREATE TEMP TABLE doc_rel_shipment(
				id uuid PRIMARY KEY, number text NOT NULL, date timestamptz NOT NULL,
				posted bool NOT NULL DEFAULT false, deletion_mark bool NOT NULL DEFAULT false,
				basis_type text, basis_id uuid
			) ON COMMIT DROP;
			CREATE TEMP TABLE doc_rel_invoice(
				id uuid PRIMARY KEY, number text NOT NULL, date timestamptz NOT NULL,
				posted bool NOT NULL DEFAULT false, deletion_mark bool NOT NULL DEFAULT false,
				basis_type text, basis_id uuid
			) ON COMMIT DROP;
			CREATE TEMP TABLE doc_rel_note(
				id uuid PRIMARY KEY, number text NOT NULL, date timestamptz NOT NULL,
				posted bool NOT NULL DEFAULT false, deletion_mark bool NOT NULL DEFAULT false,
				order_id uuid REFERENCES doc_rel_order(id)
			) ON COMMIT DROP;
		`)
		if err != nil {
			return err
		}

		t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
		orderID, ship1ID, ship2ID, invoiceID, noteID := id.New(), id.New(), id.New(), id.New(), id.New()
		_, err = q.Exec(txCtx, `INSERT INTO doc_rel_order(id, number, date, posted) VALUES ($1, 'ORD-1', $2, true)`, orderID, t0)
		if err != nil {
			return err
		}
		_, err = q.Exec(txCtx, `INSERT INTO doc_rel_shipment(id, number, date, posted, basis_type, basis_id) VALUES
			($1, 'SHP-1', $2, true, 'RelOrder', $5),
			($3, 'SHP-2', $4, false, 'RelOrder', $5)`,
			ship1ID, t0.Add(time.Hour), ship2ID, t0.Add(2*time.Hour), orderID)
		if err != nil {
			return err
		}
		_, err = q.Exec(txCtx, `INSERT INTO doc_rel_invoice(id, number, date, posted, basis_type, basis_id)
			VALUES ($1, 'INV-1', $2, true, 'RelShipment', $3)`, invoiceID, t0.Add(3*time.Hour), ship1ID)
		if err != nil {
			return err
		}
		_, err = q.Exec(txCtx, `INSERT INTO doc_rel_note(id, number, date, posted, order_id)
			VALUES ($1, 'NOTE-1', $2, false, $3)`, noteID, t0.Add(4*time.Hour), orderID)
		if err != nil {
			return err
		}

		makeDef := func(name, key, table, singular string, allowedBasis []string) metadata.EntityDef {
			fields := []metadata.FieldDef{
				{Name: "id", DBColumn: "id"},
				{Name: "number", DBColumn: "number"},
				{Name: "date", DBColumn: "date"},
				{Name: "posted", DBColumn: "posted"},
				{Name: "deletionMark", DBColumn: "deletion_mark"},
			}
			if len(allowedBasis) > 0 {
				fields = append(fields, metadata.FieldDef{
					Name: "basis", DBColumn: "basis", Type: metadata.TypeTypedRef, AllowedRefTypes: allowedBasis,
				})
			}
			return metadata.EntityDef{
				Name:           name,
				Key:            key,
				Type:           metadata.TypeDocument,
				TableName:      table,
				RoutePrefix:    key,
				ReadPermission: "document:" + key + ":read",
				ReadModel:      relatedTreeDoc{},
				Fields:         fields,
				Presentation:   metadata.Presentation{Singular: singular, Plural: singular},
			}
		}

		registry := metadata.NewRegistry()
		registry.Register(makeDef("RelOrder", "rel_order", "doc_rel_order", "Заказ", nil))
		registry.Register(makeDef("RelShipment", "rel_shipment", "doc_rel_shipment", "Отгрузка", []string{"RelOrder"}))
		registry.Register(makeDef("RelInvoice", "rel_invoice", "doc_rel_invoice", "Счёт", []string{"RelShipment"}))
		registry.Register(metadata.EntityDef{
			Name:           "RelNote",
			Key:            "rel_note",
			Type:           metadata.TypeDocument,
			TableName:      "doc_rel_note",
			RoutePrefix:    "rel_note",
			ReadPermission: "document:rel_note:read",
			ReadModel:      relatedNoteDoc{},
			Fields: []metadata.FieldDef{
				{Name: "id", DBColumn: "id"},
				{Name: "number", DBColumn: "number"},
				{Name: "date", DBColumn: "date"},
				{Name: "posted", DBColumn: "posted"},
				{Name: "deletionMark", DBColumn: "deletion_mark"},
				{Name: "orderId", DBColumn: "order_id", Type: metadata.TypeReference, ReferenceType: "rel_order"},
			},
			Presentation: metadata.Presentation{Singular: "Заметка", Plural: "Заметки"},
		})
		registry.RegisterReferenceMapping("rel_order", "RelOrder")

		repo := NewRelatedDocRepo(registry)
		withPerms := func(perms ...string) context.Context {
			return readaccess.WithService(
				appctx.WithUser(txCtx, &appctx.UserContext{UserID: id.New().String(), Permissions: perms}),
				NewAuthorizedReadService(registry, nil),
			)
		}

		fullCtx := withPerms("document:rel_order:read", "document:rel_shipment:read", "document:rel_invoice:read", "document:rel_note:read")
		for _, tc := range []struct {
			name       string
			entityName string
			entityID   id.ID
			wantFlat   int
		}{
			{"from root", "RelOrder", orderID, 1},
			{"from middle", "RelShipment", ship1ID, 0},
			{"from leaf", "RelInvoice", invoiceID, 0},
		} {
			res, err := repo.FindRelatedDocuments(fullCtx, domain.RelatedDocumentsRequest{
				EntityName: tc.entityName,
				EntityID:   tc.entityID,
			})
			require.NoError(t, err, tc.name)
			require.NotNil(t, res.Tree, tc.name)
			require.Equal(t, orderID, res.Tree.ID, tc.name)
			require.Equal(t, tc.entityID == orderID, res.Tree.IsCurrent, tc.name)
			require.Len(t, res.Tree.Children, 2, tc.name)
			require.Equal(t, ship1ID, res.Tree.Children[0].ID, tc.name)
			require.Equal(t, tc.entityID == ship1ID, res.Tree.Children[0].IsCurrent, tc.name)
			require.Equal(t, ship2ID, res.Tree.Children[1].ID, tc.name)
			require.Len(t, res.Tree.Children[0].Children, 1, tc.name)
			require.Equal(t, invoiceID, res.Tree.Children[0].Children[0].ID, tc.name)
			require.Equal(t, tc.entityID == invoiceID, res.Tree.Children[0].Children[0].IsCurrent, tc.name)
			require.Len(t, res.FlatGroups, tc.wantFlat, tc.name)
			if tc.wantFlat == 1 {
				require.Equal(t, "RelNote", res.FlatGroups[0].EntityName)
				require.Len(t, res.FlatGroups[0].Items, 1)
				require.Equal(t, noteID, res.FlatGroups[0].Items[0].ID)
			}
		}

		// From a document linked by an outgoing document FK (without basis), RelatedDocuments must show the target document.
		fromNote, err := repo.FindRelatedDocuments(fullCtx, domain.RelatedDocumentsRequest{
			EntityName: "RelNote",
			EntityID:   noteID,
		})
		require.NoError(t, err)
		require.NotNil(t, fromNote.Tree)
		require.Equal(t, noteID, fromNote.Tree.ID)
		require.Len(t, fromNote.FlatGroups, 1)
		require.Equal(t, "RelOrder", fromNote.FlatGroups[0].EntityName)
		require.Len(t, fromNote.FlatGroups[0].Items, 1)
		require.Equal(t, orderID, fromNote.FlatGroups[0].Items[0].ID)

		// Without read permission on RelOrder, outgoing FK must stay hidden.
		noteOnlyCtx := withPerms("document:rel_note:read")
		fromNoteRestricted, err := repo.FindRelatedDocuments(noteOnlyCtx, domain.RelatedDocumentsRequest{
			EntityName: "RelNote",
			EntityID:   noteID,
		})
		require.NoError(t, err)
		require.Empty(t, fromNoteRestricted.FlatGroups)

		// User without read access to the root RelOrder sees a pruned tree rooted at RelShipment.
		prunedCtx := withPerms("document:rel_shipment:read", "document:rel_invoice:read")
		pruned, err := repo.FindRelatedDocuments(prunedCtx, domain.RelatedDocumentsRequest{
			EntityName: "RelInvoice",
			EntityID:   invoiceID,
		})
		require.NoError(t, err)
		require.NotNil(t, pruned.Tree)
		require.Equal(t, ship1ID, pruned.Tree.ID)
		require.Equal(t, "RelShipment", pruned.Tree.EntityName)
		require.False(t, pruned.Tree.IsCurrent)
		require.Len(t, pruned.Tree.Children, 1)
		require.Equal(t, invoiceID, pruned.Tree.Children[0].ID)
		require.True(t, pruned.Tree.Children[0].IsCurrent)

		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
}
