ALTER TABLE star_tower ADD COLUMN stamina INTEGER NOT NULL DEFAULT 60 CHECK (stamina >= 0);

-- Carry over any unused paid attempts on the changeover game day (05:00 UTC+8).
UPDATE star_tower SET stamina = stamina + MIN(bought, MAX(0, 2 + bought - used))
WHERE bought > 0 AND day = CAST(strftime('%Y%m%d', 'now', '+3 hours') AS INTEGER);
