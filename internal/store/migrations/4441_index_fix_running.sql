-- One running index change per database. Rows left at running by an earlier restart are closed first.
UPDATE database_index_fixes SET state = 'failed', error = 'the control plane restarted during this change' WHERE state = 'running';
CREATE UNIQUE INDEX database_index_fixes_running ON database_index_fixes (database_name) WHERE state = 'running';
