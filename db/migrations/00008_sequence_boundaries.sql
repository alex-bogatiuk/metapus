-- Boundaries of the sequences of documents (последовательности документов,
-- entity.SequenceRule): per sequence, the moment up to which every document
-- of it was taken into account by a posted closing, such as the month
-- closing that costs the stock. The document repository moves a boundary
-- back when a document of the sequence dated before it is posted, reposted
-- or unposted, and forward to a period's end when the document closing the
-- period is posted. A sequence without a row was never closed. A sequence can
-- be split by a column of its documents (SequenceRule.By), such as the
-- organization: each value has its own boundary.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE sys_sequence_boundaries (
 sequence   TEXT        NOT NULL,
 partition  UUID        NOT NULL,
 boundary   TIMESTAMPTZ NOT NULL,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY (sequence, partition)
);
COMMENT ON TABLE sys_sequence_boundaries IS 'Границы последовательностей документов: до boundary все документы последовательности учтены проведённым закрытием';
COMMENT ON COLUMN sys_sequence_boundaries.partition IS 'Значение колонки, по которой разделена последовательность, например организация; нулевой UUID — последовательность не разделена';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_sequence_boundaries;
-- +goose StatementEnd
