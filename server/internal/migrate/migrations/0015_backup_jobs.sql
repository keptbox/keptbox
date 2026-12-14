-- A person can send backups to more than one place, each with its own folders: a disk at home
-- and a cloud. The old table allowed one.
CREATE TABLE backup_jobs (
    user_id      TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target       TEXT    NOT NULL,
    repo         TEXT    NOT NULL,
    key          TEXT    NOT NULL,
    folders      TEXT,
    last_run_at  INTEGER,
    last_ok_at   INTEGER,
    last_error   TEXT,
    last_files   INTEGER,
    last_sent    INTEGER,
    last_skipped INTEGER,
    PRIMARY KEY (user_id, target)
);
INSERT INTO backup_jobs (user_id, target, repo, key, folders, last_run_at, last_ok_at, last_error, last_files, last_sent, last_skipped)
    SELECT user_id, target, repo, key, folders, last_run_at, last_ok_at, last_error, last_files, last_sent, last_skipped FROM backup_settings;
DROP TABLE backup_settings;
