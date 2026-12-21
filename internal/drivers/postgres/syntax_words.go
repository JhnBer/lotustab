package postgres

// Word lists for the query editor, separated by spaces.

// postgresKeywords are common non-reserved keywords.
const postgresKeywords = `
abort add after aggregate alter always attach begin by cache call cascade cascaded close cluster
comment commit conflict connection constraints content copy cube current cycle database declare
delete depends detach disable discard drop each enable escape event exclude excluded exclusive
execute exists explain extension filter first following force function functions generated global
grouping groups if immutable include increment index indexes inherits insert instead isolation
language last level listen local lock logged matched materialized maxvalue merge minvalue move next
no nothing notify nowait nulls of off options over overriding owned owner partition policy preceding
prepare prepared privileges procedure publication range recursive refresh reindex release rename
repeatable replace reset restart restrict returns revoke role rollback rollup routine rows rule
savepoint schema security sequence sequences serializable server set sets share show skip stable
start statement statistics stored strict subscription system tables tablespace temp temporary
transaction trigger truncate type unlisten unlogged until update usage vacuum valid validate values
view views volatile within without work write
`

// postgresReservedWords comes from pg_get_keywords() of PostgreSQL 18, catcode R and T.
const postgresReservedWords = `
all analyse analyze and any array as asc asymmetric authorization binary both case cast check
collate collation column concurrently constraint create cross current_catalog current_date
current_role current_schema current_time current_timestamp current_user default deferrable desc
distinct do else end except false fetch for foreign freeze from full grant group having ilike in
initially inner intersect into is isnull join lateral leading left like limit localtime
localtimestamp natural not notnull null offset on only or order outer overlaps placing primary
references returning right select session_user similar some symmetric system_user table tablesample
then to trailing true union unique user using variadic verbose when where window with
`

// postgresTypes are built-in type names.
const postgresTypes = `
bigint bigserial bit bool boolean box bytea char character cidr circle citext date daterange decimal
double float4 float8 inet int int2 int4 int4range int8 int8range integer interval json jsonb
jsonpath line lseg macaddr macaddr8 money numeric numrange oid path point polygon precision real
regclass regtype serial smallint smallserial text time timestamp timestamptz timetz tsquery tsrange
tstzrange tsvector uuid varbit varchar varying xml zone
`

// postgresFunctions are commonly used built-in functions.
const postgresFunctions = `
abs age array_agg array_append array_cat array_dims array_fill array_length array_lower array_ndims
array_position array_positions array_prepend array_remove array_replace array_to_json
array_to_string array_upper ascii avg bit_and bit_length bit_or bit_xor bool_and bool_or btrim
cardinality ceil ceiling char_length clock_timestamp coalesce concat concat_ws convert_from
convert_to corr cos cot count covar_pop covar_samp cume_dist current_database current_schemas
current_setting currval date_bin date_part date_trunc decode degrees dense_rank encode every exp
extract first_value floor format format_type gen_random_uuid generate_series generate_subscripts
greatest has_database_privilege has_schema_privilege has_table_privilege hashtext host initcap
isfinite json_agg json_array_elements json_array_elements_text json_array_length json_build_array
json_build_object json_each json_each_text json_extract_path json_extract_path_text json_object
json_object_agg json_object_keys json_populate_record json_populate_recordset json_strip_nulls
json_to_record json_to_recordset json_typeof jsonb_agg jsonb_array_elements
jsonb_array_elements_text jsonb_array_length jsonb_build_array jsonb_build_object jsonb_each
jsonb_each_text jsonb_extract_path jsonb_extract_path_text jsonb_insert jsonb_object
jsonb_object_agg jsonb_object_keys jsonb_path_exists jsonb_path_match jsonb_path_query
jsonb_path_query_array jsonb_path_query_first jsonb_populate_record jsonb_pretty jsonb_set
jsonb_set_lax jsonb_strip_nulls jsonb_to_record jsonb_to_recordset jsonb_typeof justify_days
justify_hours justify_interval lag last_value lastval lead least length ln log log10 lower lpad
ltrim make_date make_interval make_time make_timestamp make_timestamptz masklen max md5 min mod mode
nextval now nth_value ntile nullif numnode obj_description octet_length overlay percent_rank
percentile_cont percentile_disc pg_advisory_lock pg_advisory_unlock pg_advisory_xact_lock
pg_backend_pid pg_cancel_backend pg_column_size pg_database_size pg_get_constraintdef
pg_get_functiondef pg_get_indexdef pg_get_serial_sequence pg_get_viewdef pg_indexes_size
pg_is_in_recovery pg_relation_size pg_size_pretty pg_sleep pg_table_size pg_terminate_backend
pg_total_relation_size pg_try_advisory_lock pg_typeof phraseto_tsquery pi plainto_tsquery position
power quote_ident quote_literal quote_nullable radians random range_agg rank regexp_count
regexp_instr regexp_like regexp_match regexp_matches regexp_replace regexp_split_to_array
regexp_split_to_table regexp_substr regr_slope repeat reverse round row_number row_to_json rpad
rtrim scale set_config setseed setval sha256 sha512 sign sin split_part sqrt starts_with
statement_timestamp stddev stddev_pop stddev_samp string_agg string_to_array string_to_table strpos
substr substring sum tan timeofday to_char to_date to_hex to_json to_jsonb to_number to_regclass
to_timestamp to_tsquery to_tsvector transaction_timestamp translate trim trunc ts_headline ts_rank
ts_rank_cd txid_current unnest upper uuidv7 var_pop var_samp variance version websearch_to_tsquery
width_bucket xmlagg
`
