-- 玩家标签：档案页用于标记 VIP / 观察中 / 外挂嫌疑等
ALTER TABLE players ADD COLUMN tags TEXT NOT NULL DEFAULT '';

-- 备份异地存储状态：''=未上传, pending/uploading/uploaded/failed
ALTER TABLE backups ADD COLUMN remote_state TEXT NOT NULL DEFAULT '';
ALTER TABLE backups ADD COLUMN remote_url TEXT NOT NULL DEFAULT '';

-- 指令礼包：一组下发给玩家的指令模板
CREATE TABLE gift_packs (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	lines TEXT NOT NULL,
	auto_join INTEGER NOT NULL DEFAULT 0,
	only_new INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	updated_by TEXT NOT NULL DEFAULT ''
);

-- 礼包发放记录，同时用于「新玩家只发一次」的去重
CREATE TABLE gift_deliveries (
	id TEXT PRIMARY KEY,
	pack_id TEXT NOT NULL,
	steam_id TEXT NOT NULL,
	player_name TEXT NOT NULL DEFAULT '',
	actor_id TEXT NOT NULL DEFAULT '',
	sent INTEGER NOT NULL DEFAULT 0,
	detail TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX idx_gift_deliveries_pack ON gift_deliveries(pack_id, steam_id);

CREATE INDEX idx_gift_deliveries_created ON gift_deliveries(created_at);
