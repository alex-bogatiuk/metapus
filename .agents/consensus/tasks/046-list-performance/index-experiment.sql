-- Run with psql in a disposable migrated tenant. Only temp relations are written.
\set ON_ERROR_STOP on
BEGIN;
CREATE TEMP TABLE seed AS
 SELECT gen_random_uuid_v7() AS id, TIMESTAMPTZ '2025-01-01 00:00+00' + i * interval '1 minute' AS stamp,
        (i%10<>0) AS deletion_mark
 FROM generate_series(1,120000) i;
CREATE TEMP TABLE full_rows (LIKE seed);
CREATE TEMP TABLE live_rows (LIKE seed);
CREATE INDEX full_order ON full_rows(stamp,id);
CREATE INDEX live_order ON live_rows(stamp,id) WHERE NOT deletion_mark;
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) INSERT INTO full_rows SELECT * FROM seed;
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) INSERT INTO live_rows SELECT * FROM seed;
ANALYZE full_rows;
ANALYZE live_rows;
SELECT pg_relation_size('full_order') AS full_bytes, pg_relation_size('live_order') AS live_bytes;
SET LOCAL plan_cache_mode = force_generic_plan;
PREPARE all_rows(boolean) AS SELECT * FROM full_rows WHERE deletion_mark=$1 ORDER BY stamp DESC,id DESC LIMIT 101;
PREPARE dynamic_rows(boolean) AS SELECT * FROM live_rows WHERE deletion_mark=$1 ORDER BY stamp DESC,id DESC LIMIT 101;
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) EXECUTE all_rows(false);
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) EXECUTE dynamic_rows(false);
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT * FROM live_rows WHERE NOT deletion_mark ORDER BY stamp DESC,id DESC LIMIT 101;
DEALLOCATE all_rows;
DEALLOCATE dynamic_rows;
ROLLBACK;
