package dbcollation

import "strings"

// markerSetting is a database setting that records the library after a rebuild where Postgres cannot
// record a version itself: before 15, or when the library changed between musl and glibc.
const markerSetting = "levelrail.collation_library"

const serverSQL = `SELECT json_build_object(
  'major', current_setting('server_version_num')::int / 10000,
  'patch', current_setting('server_version_num')::int % 10000,
  'musl', version() ~* 'musl|alpine',
  'replica', pg_is_in_recovery(),
  'standbys', (SELECT count(*) FROM pg_stat_replication WHERE state <> 'backup'),
  'copying', (SELECT count(*) FROM pg_stat_replication WHERE state = 'backup')
    + (SELECT count(*) FROM pg_stat_activity WHERE application_name IN ('pg_dump', 'pg_dumpall', 'pg_restore', 'pg_basebackup')),
  'rebuilding', EXISTS (SELECT 1 FROM pg_stat_activity WHERE starts_with(application_name, '` + rebuildAppPrefix + `')),
  'databases', (SELECT json_agg(json_build_object('name', datname, 'connect', datallowconn) ORDER BY datname)
    FROM pg_database WHERE datname <> 'template0'));
`

// Collations that compare bytes never change with the library.
const byteLocale = `(lower($) IN ('c', 'posix') OR lower($) LIKE 'c.%')`

func bytewise(column string) string { return strings.ReplaceAll(byteLocale, "$", column) }

// databaseSQL reads everything one database's verdict needs in one statement.
func databaseSQL(major int) string {
	// ref: b17290b2f328
	sorted := "NOT " + bytewise("me.datcollate")
	recorded := `(SELECT collversion FROM pg_collation c, me WHERE c.collprovider = 'c' AND c.collversion IS NOT NULL
      AND NOT ` + bytewise("c.collcollate") + ` AND c.collencoding IN (-1, me.encoding) ORDER BY c.oid LIMIT 1)`
	actual := "(SELECT version FROM libc)"
	nullsEqual, multirange := "false", "r.rngtypid"
	if major >= 14 {
		multirange = "r.rngmultitypid"
	}
	if major >= 15 {
		sorted = "CASE me.datlocprovider WHEN 'c' THEN " + sorted + " WHEN 'b' THEN false ELSE true END"
		recorded = "(SELECT datcollversion FROM me)"
		actual = "(SELECT pg_database_collation_actual_version(oid) FROM me)"
		nullsEqual = "i.indnullsnotdistinct"
	}
	r := strings.NewReplacer("{sorted}", sorted, "{recorded}", recorded, "{actual}", actual, "{nulls_equal}", nullsEqual,
		"{byte_c}", bytewise("c.collcollate"), "{multirange}", multirange, "{marker}", markerSetting)
	return r.Replace(databaseSQLTemplate)
}

// Index columns show their collation in indcollation. Three uses do not and are matched on their own: types that
// carry their own (ranges, rows, and jsonb with the default, id 100), and a WHERE or expression that compares text with < or >.
const databaseSQLTemplate = `WITH RECURSIVE me AS MATERIALIZED (SELECT * FROM pg_database WHERE datname = current_database()),
libc AS MATERIALIZED (
  SELECT pg_collation_actual_version(c.oid) AS version FROM pg_collation c, me
  WHERE c.collprovider = 'c' AND NOT {byte_c} AND c.collencoding IN (-1, me.encoding) ORDER BY c.oid LIMIT 1),
dflt AS MATERIALIZED (SELECT {sorted} AS sorted FROM me),
textcmp AS MATERIALIZED (SELECT oid FROM pg_operator WHERE oprcode IN ('text_lt'::regproc, 'text_le'::regproc, 'text_gt'::regproc,
  'text_ge'::regproc, 'bpcharlt'::regproc, 'bpcharle'::regproc, 'bpchargt'::regproc, 'bpcharge'::regproc)),
idx AS MATERIALIZED (
  SELECT i.*, c.relname, c.relfilenode, n.nspname, t.relname AS tab, am.amname, i.indisvalid AND i.indisready AS usable
  FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_class t ON t.oid = i.indrelid JOIN pg_am am ON am.oid = c.relam
  WHERE c.relkind = 'i' AND c.relpersistence <> 't' AND n.nspname <> 'pg_toast'),
keys AS MATERIALIZED (
  SELECT i.indexrelid, i.amname = 'hash' AS hashed, u.coll, a.atttypid
  FROM idx i CROSS JOIN LATERAL unnest(i.indcollation, i.indclass) WITH ORDINALITY u(coll, cls, n)
    JOIN pg_opclass oc ON oc.oid = u.cls JOIN pg_opfamily f ON f.oid = oc.opcfamily
    JOIN pg_attribute a ON a.attrelid = i.indexrelid AND a.attnum = u.n
  WHERE f.opfname NOT IN ('text_pattern_ops', 'bpchar_pattern_ops', 'record_image_ops')),
typ(root, typid) AS (
  SELECT atttypid, atttypid FROM keys
  UNION
  SELECT typ.root, part.typid FROM typ JOIN pg_type ty ON ty.oid = typ.typid CROSS JOIN LATERAL (
    SELECT ty.typbasetype WHERE ty.typtype = 'd'
    UNION ALL SELECT ty.typelem WHERE ty.typcategory = 'A'
    UNION ALL SELECT r.rngsubtype FROM pg_range r WHERE ty.oid IN (r.rngtypid, {multirange})
    UNION ALL SELECT a.atttypid FROM pg_attribute a WHERE ty.typtype = 'c' AND a.attrelid = ty.typrelid AND a.attnum > 0 AND NOT a.attisdropped
  ) part(typid)),
typcoll AS MATERIALIZED (
  SELECT typ.root, r.rngcollation AS coll FROM typ JOIN pg_range r ON typ.typid IN (r.rngtypid, {multirange})
  UNION SELECT typ.root, a.attcollation FROM typ JOIN pg_type ty ON ty.oid = typ.typid AND ty.typtype = 'c'
    JOIN pg_attribute a ON a.attrelid = ty.typrelid AND a.attnum > 0 AND NOT a.attisdropped
  UNION SELECT typ.root, 100::oid FROM typ WHERE typ.typid = 'jsonb'::regtype),
uses AS MATERIALIZED (
  SELECT indexrelid, coll, hashed FROM keys
  UNION SELECT k.indexrelid, t.coll, k.hashed FROM keys k JOIN typcoll t ON t.root = k.atttypid
  UNION SELECT i.indexrelid, m.found[1]::oid, false FROM idx i CROSS JOIN LATERAL regexp_matches(
    coalesce(i.indpred::text, '') || coalesce(i.indexprs::text, ''),
    (SELECT ':opno (?:' || string_agg(oid::text, '|') || ') [^{}]*:inputcollid ([0-9]+)' FROM textcmp), 'g') m(found)),
coll AS MATERIALIZED (
  SELECT c.oid, c.collprovider = 'd' AS dflt, c.collisdeterministic AS det,
    CASE c.collprovider WHEN 'd' THEN (SELECT sorted FROM dflt) WHEN 'b' THEN false WHEN 'c' THEN NOT {byte_c} ELSE true END AS sorted,
    c.collversion AS recorded,
    CASE WHEN c.collprovider IN ('c', 'i') THEN pg_collation_actual_version(c.oid) END AS actual
  FROM pg_collation c
  WHERE c.oid IN (SELECT coll FROM uses UNION SELECT unnest(partcollation) FROM pg_partitioned_table)),
used AS MATERIALIZED (
  SELECT u.indexrelid, bool_or(co.dflt) AS dflt, bool_or(NOT co.dflt AND co.recorded IS NOT NULL AND co.actual IS NOT NULL AND co.recorded <> co.actual) AS stale,
    bool_or(NOT co.dflt AND (co.recorded IS NULL) <> (co.actual IS NULL)) AS stale_null
  FROM uses u JOIN idx i USING (indexrelid) JOIN coll co ON co.oid = u.coll AND co.sorted
  WHERE NOT (u.hashed AND co.det) AND i.usable AND pg_relation_size(i.indrelid) > 0
  GROUP BY u.indexrelid),
parts AS MATERIALIZED (
  SELECT c.oid, bool_or(NOT co.dflt AND co.recorded IS NOT NULL AND co.actual IS NOT NULL AND co.recorded <> co.actual) AS stale,
    bool_or(NOT co.dflt AND (co.recorded IS NULL) <> (co.actual IS NULL)) AS stale_null
  FROM pg_class c CROSS JOIN LATERAL pg_partition_ancestors(c.oid) an JOIN pg_partitioned_table ap ON ap.partrelid = an.relid AND ap.partstrat = 'r'
    CROSS JOIN LATERAL unnest(ap.partcollation) pc(coll) JOIN coll co ON co.oid = pc.coll AND co.sorted
  WHERE c.relispartition AND c.relkind = 'r' GROUP BY c.oid)
SELECT json_build_object(
  'recorded', coalesce({recorded}, ''),
  'actual', coalesce({actual}, ''),
  'libc', coalesce((SELECT version FROM libc), ''),
  'icu', coalesce((SELECT pg_collation_actual_version(oid) FROM pg_collation WHERE collname = 'und-x-icu' AND collnamespace = 'pg_catalog'::regnamespace LIMIT 1), ''),
  'sorted', (SELECT sorted FROM dflt),
  'marker', coalesce((SELECT substr(cfg, length('{marker}=') + 1) FROM me, pg_db_role_setting s, unnest(s.setconfig) cfg
    WHERE s.setdatabase = me.oid AND s.setrole = 0 AND starts_with(cfg, '{marker}=') LIMIT 1), ''),
  'indexes', coalesce((SELECT json_agg(json_build_object(
      'oid', i.indexrelid::bigint, 'file', i.relfilenode::bigint, 'table_oid', i.indrelid::bigint,
      'schema', i.nspname, 'table', i.tab, 'index', i.relname, 'bytes', pg_relation_size(i.indexrelid),
      'unique', i.indisunique, 'exclusion', i.indisexclusion, 'definition', md5(pg_get_indexdef(i.indexrelid)),
      'constraint', coalesce((SELECT conname FROM pg_constraint k WHERE k.conindid = i.indexrelid AND k.contype IN ('p', 'u', 'x') LIMIT 1), ''),
      'columns', (SELECT string_agg(pg_get_indexdef(i.indexrelid, g, true), ', ' ORDER BY g) FROM generate_series(1, i.indnkeyatts) g),
      'nulls_equal', {nulls_equal},
      'plain_columns', CASE WHEN i.indexprs IS NULL AND i.indpred IS NULL AND NOT EXISTS (
          SELECT 1 FROM pg_attribute a JOIN pg_type ty ON ty.oid = a.atttypid
          WHERE a.attrelid = i.indexrelid AND ty.typnamespace <> 'pg_catalog'::regnamespace)
        THEN (SELECT json_agg(a.attname ORDER BY k.n) FROM unnest(i.indkey) WITH ORDINALITY k(att, n)
          JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.att WHERE k.n <= i.indnkeyatts) END,
      'default', u.dflt, 'stale', u.stale, 'stale_null', u.stale_null) ORDER BY i.nspname, i.relname)
    FROM idx i JOIN used u USING (indexrelid) WHERE u.dflt OR u.stale OR u.stale_null), '[]'::json),
  'invalid', coalesce((SELECT json_agg(json_build_object('oid', i.indexrelid::bigint, 'schema', i.nspname, 'table', i.tab, 'index', i.relname,
      'leftover', i.relname ~ '_cc(new|old)[0-9]*$' AND EXISTS (SELECT 1 FROM idx o WHERE o.indrelid = i.indrelid AND o.usable
        AND o.indisunique = i.indisunique AND o.indkey::text = i.indkey::text AND o.indclass::text = i.indclass::text
        AND o.indcollation::text = i.indcollation::text AND o.amname = i.amname
        AND pg_get_expr(o.indexprs, o.indrelid) IS NOT DISTINCT FROM pg_get_expr(i.indexprs, i.indrelid)
        AND pg_get_expr(o.indpred, o.indrelid) IS NOT DISTINCT FROM pg_get_expr(i.indpred, i.indrelid))) ORDER BY i.nspname, i.relname)
    FROM idx i WHERE NOT i.usable AND NOT EXISTS (SELECT 1 FROM pg_stat_progress_create_index p WHERE p.index_relid = i.indexrelid OR p.relid = i.indrelid)), '[]'::json),
  'partitions', coalesce((SELECT json_agg(json_build_object('oid', c.oid::bigint, 'schema', n.nspname, 'table', c.relname, 'stale', parts.stale, 'stale_null', parts.stale_null,
      'plain', NOT EXISTS (SELECT 1 FROM pg_partition_ancestors(c.oid) an JOIN pg_partitioned_table ap ON ap.partrelid = an.relid
        WHERE ap.partexprs IS NOT NULL OR EXISTS (SELECT 1 FROM unnest(ap.partattrs) pa(att) JOIN pg_attribute a ON a.attrelid = ap.partrelid AND a.attnum = pa.att
          JOIN pg_type ty ON ty.oid = a.atttypid WHERE ty.typnamespace <> 'pg_catalog'::regnamespace))) ORDER BY n.nspname, c.relname)
    FROM parts JOIN pg_class c USING (oid) JOIN pg_namespace n ON n.oid = c.relnamespace), '[]'::json),
  'extensions', coalesce((SELECT json_agg(json_build_object('name', e.extname, 'installed', e.extversion, 'available', a.default_version) ORDER BY e.extname)
    FROM pg_extension e JOIN pg_available_extensions a ON a.name = e.extname WHERE a.default_version <> e.extversion), '[]'::json));
`

// refreshCollationsSQL accepts the versions of named collations. Postgres refuses it when one side has no version.
const refreshCollationsSQL = `DO $$ DECLARE r record; BEGIN
  FOR r IN SELECT n.nspname, c.collname FROM pg_collation c JOIN pg_namespace n ON n.oid = c.collnamespace
    WHERE c.collprovider IN ('c', 'i') AND c.collencoding IN (-1, (SELECT encoding FROM pg_database WHERE datname = current_database()))
      AND c.collversion <> pg_collation_actual_version(c.oid)
  LOOP EXECUTE format('ALTER COLLATION %I.%I REFRESH VERSION', r.nspname, r.collname); END LOOP;
END $$;
`
