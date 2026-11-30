CREATE TABLE jobs (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	state TEXT NOT NULL,
	progress INTEGER NOT NULL DEFAULT 0,
	message TEXT NOT NULL DEFAULT '',
	payload TEXT NOT NULL DEFAULT '{}',
	result TEXT NOT NULL DEFAULT '{}',
	error_code TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	actor_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	started_at INTEGER,
	ended_at INTEGER
);

CREATE INDEX idx_jobs_state ON jobs(state);

CREATE INDEX idx_jobs_created ON jobs(created_at);

CREATE TABLE backups (
	id TEXT PRIMARY KEY,
	filename TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	kind TEXT NOT NULL,
	world TEXT NOT NULL DEFAULT '',
	game_name TEXT NOT NULL DEFAULT '',
	server_version TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	consistent INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX idx_backups_created ON backups(created_at);

CREATE TABLE players (
	steam_id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	first_seen_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	total_play_seconds INTEGER NOT NULL DEFAULT 0,
	is_admin INTEGER NOT NULL DEFAULT 0,
	is_whitelisted INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT ''
);

CREATE TABLE player_sessions (
	id TEXT PRIMARY KEY,
	steam_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	joined_at INTEGER NOT NULL,
	left_at INTEGER,
	duration_seconds INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_player_sessions_steam ON player_sessions(steam_id);

CREATE TABLE bans (
	id TEXT PRIMARY KEY,
	steam_id TEXT NOT NULL,
	player_name TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	banned_by TEXT NOT NULL DEFAULT '',
	banned_at INTEGER NOT NULL,
	expires_at INTEGER,
	lifted_at INTEGER,
	lifted_by TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'panel'
);

CREATE INDEX idx_bans_steam ON bans(steam_id);

CREATE TABLE mods (
	id TEXT PRIMARY KEY,
	folder TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '',
	author TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'upload',
	source_url TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'installed',
	installed_at INTEGER NOT NULL,
	installed_by TEXT NOT NULL DEFAULT ''
);

CREATE TABLE metric_samples (
	ts INTEGER PRIMARY KEY,
	cpu_percent REAL NOT NULL,
	mem_used INTEGER NOT NULL,
	mem_total INTEGER NOT NULL,
	swap_used INTEGER NOT NULL,
	swap_total INTEGER NOT NULL,
	disk_used INTEGER NOT NULL,
	disk_total INTEGER NOT NULL
);

CREATE TABLE scheduled_tasks (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	cron TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	options TEXT NOT NULL DEFAULT '{}',
	last_run_at INTEGER,
	next_run_at INTEGER,
	last_result TEXT NOT NULL DEFAULT ''
);
