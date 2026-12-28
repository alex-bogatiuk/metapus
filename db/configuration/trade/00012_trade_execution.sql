-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- One allocation algorithm for reports and the desk. A booking or a clock
-- never creates output. Only consumers decide which order states to include.
CREATE VIEW trade_work_shares AS
WITH parts AS (
 SELECT w.document_id, w.work_code,w.item_id,p.employee_id,p.crew_id,p.share,w.total,
        w.time_norm::numeric*w.quantity/10000 AS norm,
        SUM(p.share) OVER(PARTITION BY w.document_id,w.work_code ORDER BY p.line_no,p.line_id) AS cumulative
 FROM doc_work_orders__works w JOIN doc_work_orders__performers p
 ON p.document_id=w.document_id AND p.work_code=w.work_code
)
SELECT *, ROUND(norm*cumulative/1000000)-ROUND(norm*(cumulative-share)/1000000) AS hours,
 ROUND(total::numeric*cumulative/1000000)-ROUND(total::numeric*(cumulative-share)/1000000) AS output
FROM parts;

-- The identity of an assignment survives a rewrite of the document's lines.
-- Each revision records the command and its resulting time projection.
CREATE TABLE sys_work_execution (
 document_id uuid NOT NULL REFERENCES doc_work_orders(id),
 work_code integer NOT NULL,
 performer_id uuid NOT NULL,
 crew boolean NOT NULL,
 revision integer NOT NULL CHECK (revision>0),
 actor uuid NOT NULL,
 recorded_at timestamptz NOT NULL,
 action text NOT NULL CHECK (action IN ('start','pause','idle','resume','finish','restart','correct','void','agree')),
 reason text NOT NULL,
 target integer NOT NULL DEFAULT 0,
 effective_at timestamptz NOT NULL,
 state text NOT NULL CHECK (state IN ('ready','working','paused','idle','finished')),
 occupied tstzmultirange NOT NULL,
 work_ms bigint NOT NULL CHECK (work_ms>=0),
 idle_ms bigint NOT NULL CHECK (idle_ms>=0),
 pause_ms bigint NOT NULL CHECK (pause_ms>=0),
 basis bigint NOT NULL,
 percent_bp integer NOT NULL CHECK (percent_bp BETWEEN 0 AND 10000),
 target_minutes integer NOT NULL CHECK (target_minutes>=0),
 amount bigint NOT NULL,
 PRIMARY KEY (document_id,work_code,performer_id,crew,revision),
 CHECK (action NOT IN ('correct','void','idle','restart','agree') OR btrim(reason)<>'')
);
CREATE INDEX sys_work_execution_performer ON sys_work_execution(performer_id,crew,document_id,work_code,revision DESC);
CREATE VIEW trade_execution_current AS
 SELECT DISTINCT ON (performer_id,crew,document_id,work_code) *
 FROM sys_work_execution ORDER BY performer_id,crew,document_id,work_code,revision DESC;

CREATE FUNCTION trade_keep_execution() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'Execution history is append-only';
END $$;
CREATE TRIGGER keep_execution BEFORE UPDATE OR DELETE ON sys_work_execution
 FOR EACH ROW EXECUTE FUNCTION trade_keep_execution();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP VIEW trade_execution_current;
DROP TABLE sys_work_execution;
DROP FUNCTION trade_keep_execution();
DROP VIEW trade_work_shares;
-- +goose StatementEnd
