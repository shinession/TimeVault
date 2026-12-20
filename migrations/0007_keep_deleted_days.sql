-- TimeVault schema, version 7: how long the backups of deleted files are kept.
--
-- sources.keep_deleted_days is how many days the versions of a file or folder are kept after a backup found that
-- it is gone from the monitored folder; NULL keeps them for good. When the days are over, every version of it is
-- deleted, and the recovery points that showed it are marked partial.
--
-- The folders that exist when this migration runs get 180 days, about half a year. Nothing is deleted by the
-- migration itself: the service does that once a day.

ALTER TABLE sources
    ADD COLUMN keep_deleted_days integer CHECK (keep_deleted_days IS NULL OR keep_deleted_days BETWEEN 1 AND 3650);

UPDATE sources SET keep_deleted_days = 180;
