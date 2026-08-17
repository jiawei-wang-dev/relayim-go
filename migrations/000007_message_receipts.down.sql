DROP TABLE IF EXISTS message_delivery_receipt;

ALTER TABLE user_session
    DROP CHECK chk_user_session_read_cursor,
    DROP CHECK chk_user_session_read_nonnegative,
    DROP INDEX idx_user_session_read,
    DROP COLUMN last_read_time,
    DROP COLUMN last_read_message_created_time,
    DROP COLUMN last_read_message_id;

ALTER TABLE message
    DROP INDEX idx_message_receiver_created,
    DROP COLUMN receiver_id;
