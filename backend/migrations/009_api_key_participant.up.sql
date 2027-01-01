-- An API key can name the participant its drafts are "paid by": an app that sends drafts on somebody's
-- behalf (their phone's SMS reader, say) does not have to say who paid, because the key already does.
-- Optional: a key with no participant leaves the payer for the reviewer. The link is checked against the
-- key's own account, like every other reference, and a participant with a key cannot be removed
-- until the key is (the key would otherwise silently start sending drafts with no payer).
ALTER TABLE api_keys ADD COLUMN participant_id BIGINT;
ALTER TABLE api_keys ADD CONSTRAINT fk_api_keys_participant
    FOREIGN KEY (participant_id, account_id) REFERENCES participants (id, account_id);
