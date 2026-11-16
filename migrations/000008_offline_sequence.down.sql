DROP TABLE message_publish_identity;
ALTER TABLE user_session DROP COLUMN last_ack_offline_sequence;
DROP TABLE message_session_write_lock;
ALTER TABLE message
    DROP INDEX idx_message_session_offline,
    DROP INDEX uk_message_offline_sequence,
    DROP COLUMN offline_sequence;
