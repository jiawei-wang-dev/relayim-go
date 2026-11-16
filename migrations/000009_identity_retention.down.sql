ALTER TABLE message_publish_identity
    DROP INDEX idx_publish_identity_created,
    DROP COLUMN created_time;
