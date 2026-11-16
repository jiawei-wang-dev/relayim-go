ALTER TABLE message
    ADD COLUMN offline_sequence BIGINT NOT NULL AUTO_INCREMENT,
    ADD UNIQUE KEY uk_message_offline_sequence (offline_sequence),
    ADD KEY idx_message_session_offline (session_id, offline_sequence);

CREATE TABLE message_session_write_lock (
    session_id BIGINT NOT NULL PRIMARY KEY
) ENGINE=InnoDB;

ALTER TABLE user_session
    ADD COLUMN last_ack_offline_sequence BIGINT NOT NULL DEFAULT 0;

UPDATE user_session SET last_ack_message_id=0,last_ack_time=NULL WHERE last_ack_message_id<>0;

CREATE TABLE message_publish_identity (
    sender_id BIGINT NOT NULL,
    client_message_id VARCHAR(64) NOT NULL,
    event_payload MEDIUMBLOB NOT NULL,
    PRIMARY KEY (sender_id, client_message_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
