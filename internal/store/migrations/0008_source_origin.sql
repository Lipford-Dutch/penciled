-- What a calendar source was last read from (a hash of an ICS feed's URL; ''
-- for sources whose name already says it). When a feed is removed and one
-- with the same name is added, or its URL is edited, the origin no longer
-- matches and the source counts as never synced until the new one is read.
ALTER TABLE calendar_sources ADD COLUMN origin TEXT NOT NULL DEFAULT '';
