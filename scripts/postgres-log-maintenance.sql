\set ON_ERROR_STOP on
-- Run with psql -X on the log database, outside a transaction.
SET lock_timeout = '3s';
SET statement_timeout = '30min';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_logs_five_hour_key ON logs (upstream_five_hour_key);
DO $$
BEGIN
 IF NOT EXISTS (
  SELECT FROM pg_index i WHERE i.indrelid='logs'::regclass
    AND i.indexrelid='idx_logs_five_hour_key'::regclass AND i.indisvalid
    AND i.indisready AND i.indpred IS NULL AND i.indnatts=1
    AND pg_get_indexdef(i.indexrelid,1,true)='upstream_five_hour_key'
 ) THEN RAISE EXCEPTION 'Check definition or incomplete build of idx_logs_five_hour_key'; END IF;
END $$;

-- Keep the constraint and remove only an equivalent standalone unique index.
-- Opt in after all application nodes recognize a constraint-backed index.
\if :{?deduplicate}
\if :deduplicate
SELECT format('DROP INDEX CONCURRENTLY %I.%I', ns.nspname, old.relname)
FROM pg_index a
JOIN pg_class old ON old.oid=a.indexrelid
JOIN pg_namespace ns ON ns.oid=old.relnamespace
JOIN pg_index b ON b.indrelid=a.indrelid AND b.indexrelid<>a.indexrelid
JOIN pg_class keep ON keep.oid=b.indexrelid AND keep.relam=old.relam
JOIN pg_constraint c ON c.conindid=b.indexrelid AND c.conrelid=b.indrelid
WHERE a.indrelid='logs'::regclass AND old.relname='uidx_log_lifecycle'
 AND c.contype='u' AND NOT c.condeferrable AND c.convalidated
 AND a.indisunique AND b.indisunique AND a.indisvalid AND b.indisvalid
 AND a.indisready AND b.indisready AND NOT a.indisreplident AND NOT a.indisclustered
 AND a.indnatts=1 AND a.indkey=b.indkey AND a.indclass=b.indclass
 AND a.indcollation=b.indcollation AND a.indoption=b.indoption
 AND a.indpred IS NULL AND b.indpred IS NULL
 AND pg_get_indexdef(a.indexrelid,1,true)='lifecycle_id'
 AND pg_get_indexdef(a.indexrelid) NOT LIKE '%NULLS NOT DISTINCT%'
 AND pg_get_indexdef(b.indexrelid) NOT LIKE '%NULLS NOT DISTINCT%'
 AND NOT EXISTS (SELECT FROM pg_constraint WHERE conindid=a.indexrelid)
LIMIT 1
\gexec
\endif
\endif
SELECT indexrelname,idx_scan,pg_size_pretty(pg_relation_size(indexrelid))
FROM pg_stat_user_indexes WHERE relid='logs'::regclass ORDER BY 2 DESC;
