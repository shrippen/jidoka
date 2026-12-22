-- Jidoka's own reasons as catalog keys, so each reader gets their language;
-- error keeps the English text. Errors of the system have no key.
ALTER TABLE runs ADD COLUMN error_key TEXT NOT NULL DEFAULT '';
-- The secrets the error is about: "A, B".
ALTER TABLE runs ADD COLUMN error_names TEXT NOT NULL DEFAULT '';

UPDATE runs SET error_key = 'run_error.no_key', error = 'MASTER_KEY is missing.'
    WHERE error = 'MASTER_KEY fehlt';
UPDATE runs SET error_key = 'run_error.secret',
    error_names = substr(error, length('Geheimnis fehlt: ') + 1),
    error = 'Secret missing: ' || substr(error, length('Geheimnis fehlt: ') + 1)
    WHERE error LIKE 'Geheimnis fehlt: %';
UPDATE runs SET error_key = 'run_error.running', error = 'The previous run was still running.'
    WHERE error = 'skip.running';
UPDATE runs SET error_key = 'run_error.queue', error = 'Waited too long for a free place.'
    WHERE error = 'skip.queue';
