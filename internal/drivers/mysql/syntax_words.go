package mysql

// Word lists for the query editor, separated by spaces.

// mysqlKeywords are common non-reserved keywords.
const mysqlKeywords = `
action after against algorithm always any auto_increment autocommit begin binlog cascaded charset
checksum coalesce collation columns comment commit committed compact concurrent connection contains
deallocate definer delay_key_write disable discard do duplicate dynamic enable end engine engines
escape event events exchange execute expansion extended fields first fixed flush following format
full global grants handler hash host identified import indexes invisible invoker isolation language
last level list local locked logs master materialized max_rows merge mode modify next no none nowait
nulls offset only open partial partitioning partitions password persist plugins preceding prepare
privileges processlist profile query quick rebuild reload remove reorganize repair repeatable
replica reset resource restart role rollback rollup routine row_format savepoint security
serializable session share shutdown signed skip slave slow snapshot start status storage subject
super tables tablespace temporary temptable than transaction triggers truncate unbounded uncommitted
undefined uninstall unknown user variables view visible warnings work xa
`

// mysqlReservedWords comes from information_schema.KEYWORDS of MySQL 8.4, RESERVED = 1.
const mysqlReservedWords = `
accessible add all alter analyze and as asc asensitive before between bigint binary blob both by
call cascade case change char character check collate column condition constraint continue convert
create cross cume_dist current_date current_time current_timestamp current_user cursor database
databases day_hour day_microsecond day_minute day_second dec decimal declare default delayed delete
dense_rank desc describe deterministic distinct distinctrow div double drop dual each else elseif
empty enclosed escaped except exists exit explain false fetch first_value float float4 float8 for
force foreign from fulltext function generated get grant group grouping groups having high_priority
hour_microsecond hour_minute hour_second if ignore in index infile inner inout insensitive insert
int int1 int2 int3 int4 int8 integer intersect interval into io_after_gtids io_before_gtids is
iterate join json_table key keys kill lag last_value lateral lead leading leave left like limit
linear lines load localtime localtimestamp lock long longblob longtext loop low_priority match
maxvalue mediumblob mediumint mediumtext middleint minute_microsecond minute_second mod modifies
natural no_write_to_binlog not nth_value ntile null numeric of on optimize optimizer_costs option
optionally or order out outer outfile over partition percent_rank precision primary procedure purge
range rank read read_write reads real recursive references regexp release rename repeat replace
require resignal restrict return revoke right rlike row row_number rows schema schemas
second_microsecond select sensitive separator set show signal smallint spatial specific sql
sql_big_result sql_calc_found_rows sql_small_result sqlexception sqlstate sqlwarning ssl starting
stored straight_join system table terminated then tinyblob tinyint tinytext to trailing trigger true
undo union unique unlock unsigned update usage use using utc_date utc_time utc_timestamp values
varbinary varchar varcharacter varying virtual when where while window with write xor year_month
zerofill
`

// mysqlTypes are column type names.
const mysqlTypes = `
bigint binary bit blob bool boolean char character date datetime decimal double enum float geometry
geometrycollection int integer json linestring longblob longtext mediumblob mediumint mediumtext
multilinestring multipoint multipolygon numeric point polygon real smallint text time timestamp
tinyblob tinyint tinytext unsigned varbinary varchar year zerofill
`

// mysqlFunctions are commonly used built-in functions.
const mysqlFunctions = `
abs acos adddate addtime aes_decrypt aes_encrypt any_value ascii asin atan atan2 avg benchmark bin
bin_to_uuid bit_and bit_count bit_length bit_or bit_xor cast ceil ceiling char_length
character_length coalesce coercibility compress concat concat_ws connection_id conv convert_tz cos
cot count crc32 curdate current_role curtime database date_add date_format date_sub datediff day
dayname dayofmonth dayofweek dayofyear degrees elt exp export_set extract extractvalue field
find_in_set floor format format_bytes found_rows from_base64 from_days from_unixtime get_format
get_lock greatest group_concat grouping hex hour if ifnull inet6_aton inet6_ntoa inet_aton inet_ntoa
instr is_free_lock is_used_lock is_uuid isnull json_array json_array_append json_array_insert
json_arrayagg json_contains json_contains_path json_depth json_extract json_insert json_keys
json_length json_merge_patch json_merge_preserve json_object json_objectagg json_overlaps
json_pretty json_quote json_remove json_replace json_schema_valid json_search json_set
json_storage_size json_table json_type json_unquote json_valid json_value last_day last_insert_id
lcase least length ln load_file locate log log10 log2 lower lpad ltrim makedate maketime max md5
microsecond mid min minute mod month monthname name_const now nullif oct octet_length ord period_add
period_diff pi position pow power quarter quote radians rand random_bytes regexp_instr regexp_like
regexp_replace regexp_substr release_all_locks release_lock reverse round row_count rpad rtrim
sec_to_time second session_user sha1 sha2 sign sin sleep soundex space sqrt std stddev stddev_pop
stddev_samp str_to_date strcmp subdate substr substring substring_index subtime sum sysdate
system_user tan time_format time_to_sec timediff timestampadd timestampdiff to_base64 to_days
to_seconds trim ucase uncompress unhex unix_timestamp updatexml upper user uuid uuid_short
uuid_to_bin validate_password_strength var_pop var_samp variance version week weekday weekofyear
weight_string year yearweek
`
