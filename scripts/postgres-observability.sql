\set ON_ERROR_STOP on
-- psql -X. No instance setting changes without -v configure=1.
\if :{?configure}
\if :configure
SELECT format('ALTER SYSTEM SET shared_preload_libraries = %L',
 concat_ws(',',nullif(current_setting('shared_preload_libraries'),''),'pg_stat_statements'))
WHERE NOT EXISTS (SELECT FROM regexp_split_to_table(current_setting('shared_preload_libraries'),',') AS lib
 WHERE btrim(lib,' "')='pg_stat_statements')
AND EXISTS(SELECT FROM pg_available_extensions WHERE name='pg_stat_statements')
\gexec
ALTER SYSTEM SET track_io_timing = 'on';
\endif
\endif
-- Install per database once the operator has restarted the server.
\if :{?install}
\if :install
DO $$
BEGIN
 IF NOT EXISTS (SELECT FROM regexp_split_to_table(current_setting('shared_preload_libraries'),',') AS lib WHERE btrim(lib,' "')='pg_stat_statements')
 THEN RAISE EXCEPTION 'Load pg_stat_statements and restart PostgreSQL first'; END IF;
END $$;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
\endif
\endif
SHOW shared_preload_libraries;
SHOW track_io_timing;
SELECT datname,numbackends,temp_files,temp_bytes,deadlocks,stats_reset
FROM pg_stat_database WHERE datname=current_database();
SELECT relname,seq_scan,idx_scan,n_live_tup,n_dead_tup,last_autoanalyze,last_autovacuum
FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 20;
