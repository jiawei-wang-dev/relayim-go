ALTER TABLE message
    ADD COLUMN receiver_id BIGINT NULL AFTER sender_id,
    ADD KEY idx_message_receiver_created (receiver_id, created_time, message_id);

UPDATE message m
JOIN user_session us ON us.session_id = m.session_id AND us.user_id <> m.sender_id AND us.status = 0
SET m.receiver_id = us.user_id
WHERE m.session_type = 0 AND m.receiver_id IS NULL;

ALTER TABLE user_session
    ADD COLUMN last_read_message_id BIGINT NOT NULL DEFAULT 0 AFTER last_ack_time,
    ADD COLUMN last_read_message_created_time DATETIME(3) NULL AFTER last_read_message_id,
    ADD COLUMN last_read_time DATETIME(3) NULL AFTER last_read_message_created_time,
    ADD KEY idx_user_session_read (user_id, session_id, last_read_message_created_time, last_read_message_id),
    ADD CONSTRAINT chk_user_session_read_nonnegative CHECK (last_read_message_id >= 0),
    ADD CONSTRAINT chk_user_session_read_cursor CHECK ((last_read_message_id = 0 AND last_read_message_created_time IS NULL) OR (last_read_message_id > 0 AND last_read_message_created_time IS NOT NULL));

CREATE TABLE IF NOT EXISTS message_delivery_receipt (
    message_id BIGINT NOT NULL,
    receiver_user_id BIGINT NOT NULL,
    delivered_at DATETIME(3) NOT NULL,
    created_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (message_id, receiver_user_id),
    KEY idx_message_delivery_receiver_time (receiver_user_id, delivered_at, message_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
