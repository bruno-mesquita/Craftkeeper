-- 0008_server_auto_pause: whether the server's container pauses the game while nobody plays
-- and wakes it when a player connects. Off for every server created before this migration.

ALTER TABLE servers ADD COLUMN auto_pause INTEGER NOT NULL DEFAULT 0;
